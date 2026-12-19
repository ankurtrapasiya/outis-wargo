// SPDX-License-Identifier: AGPL-3.0-only

package integrations

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kushalpandya/wargo/internal/audit"
	"github.com/kushalpandya/wargo/internal/config"
	"github.com/kushalpandya/wargo/internal/events"
	"github.com/kushalpandya/wargo/internal/httpx"
	"github.com/kushalpandya/wargo/internal/integrations/jellyfin"
	"github.com/kushalpandya/wargo/internal/notify"
)

const jfKey = "0123456789abcdef0123456789abcdef"

// Jellyfin ids in the fake: users, a series, an episode and movies.
const (
	jfUserKushal = "11111111111111111111111111111111"
	jfUserGuest  = "22222222222222222222222222222222"
	jfUserAlex   = "33333333333333333333333333333333"
	jfSeries     = "5eaa0000000000000000000000000001"
	jfEpisode    = "e0000000000000000000000000000001"
	jfMovie      = "f0000000000000000000000000000001"
	jfDune       = "d0000000000000000000000000000001"
	jfSeason     = "50000000000000000000000000000002"
	jfShow       = "5eaa0000000000000000000000000003"
)

// jfUsers: kushal, a disabled admin (guest) and an enabled admin (alex).
// The fake returns disabled users too, so the provider must skip them.
var jfUsers = fmt.Sprintf(`[
 {"Id":%q,"Name":"kushal","Policy":{"IsAdministrator":false,"IsDisabled":false}},
 {"Id":%q,"Name":"guest","Policy":{"IsAdministrator":true,"IsDisabled":true}},
 {"Id":%q,"Name":"alex","Policy":{"IsAdministrator":true,"IsDisabled":false}}]`, jfUserKushal, jfUserGuest, jfUserAlex)

type fakeJellyfinServer struct {
	*httptest.Server
	mu sync.Mutex
	// users is the /Users answer.
	users string
	// calls counts requests by path; history lists the userId of every
	// history query and latest that of every /Items/Latest query.
	calls   map[string]int
	history []string
	latest  []string
	lastW   string
	// failHistory is a user id whose history query answers 500.
	failHistory string
}

func (f *fakeJellyfinServer) count(path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[path]
}

func (f *fakeJellyfinServer) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls, f.history, f.latest = map[string]int{}, nil, nil
}

func (f *fakeJellyfinServer) total() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		n += c
	}
	return n
}

func jfItems(items ...string) string { return `{"Items":[` + strings.Join(items, ",") + `]}` }

func newFakeJellyfin(t *testing.T) *fakeJellyfinServer {
	f := &fakeJellyfinServer{users: jfUsers, calls: map[string]int{}}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.calls[r.URL.Path]++
		if r.URL.Path == "/System/Info/Public" {
			w.Write([]byte(`{"Id":"srv1","Version":"10.11.5","ProductName":"Jellyfin Server"}`))
			return
		}
		if r.Header.Get("Authorization") != `MediaBrowser Token="`+jfKey+`"` {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		q := r.URL.Query()
		switch r.URL.Path {
		case "/System/Info":
			w.Write([]byte(`{"Version":"10.11.5"}`))
		case "/Users":
			w.Write([]byte(f.users))
		case "/Sessions":
			fmt.Fprintf(w, `[
			 {"Id":"idle1","UserName":"bob","Client":"Jellyfin Web"},
			 {"Id":"sess-movie","UserName":"alex","Client":"Jellyfin Android","DeviceName":"Pixel","RemoteEndPoint":"203.0.113.7",
			  "PlayState":{"PositionTicks":10000000,"IsPaused":true,"PlayMethod":"Transcode"},
			  "NowPlayingItem":{"Id":%q,"Type":"Movie","Name":"Heat","ProductionYear":1995,"RunTimeTicks":60000000}},
			 {"Id":"SESS-EP","UserName":"kushal","Client":"Jellyfin Web","DeviceName":"Firefox","RemoteEndPoint":"192.168.1.5:51234",
			  "PlayState":{"PositionTicks":6000000000,"IsPaused":false,"PlayMethod":"DirectPlay"},
			  "NowPlayingItem":{"Id":%q,"Type":"Episode","Name":"Who Is Alive?","SeriesName":"Severance","SeriesId":%q,
			   "SeriesPrimaryImageTag":"tag","SeasonName":"Season 2","ParentIndexNumber":2,"IndexNumber":3,"RunTimeTicks":30000000000}}]`,
				jfMovie, jfEpisode, jfSeries)
		case "/Items":
			if q.Get("isPlayed") != "true" {
				http.Error(w, "unexpected", http.StatusBadRequest)
				return
			}
			u := q.Get("userId")
			f.history = append(f.history, u)
			if u == f.failHistory {
				http.Error(w, "boom", http.StatusInternalServerError)
				return
			}
			switch u {
			case jfUserKushal:
				w.Write([]byte(jfItems(
					fmt.Sprintf(`{"Id":%q,"Type":"Episode","Name":"Who Is Alive?","SeriesName":"Severance","SeriesId":%q,"SeriesPrimaryImageTag":"tag",
					 "SeasonName":"Season 2","ParentIndexNumber":2,"IndexNumber":3,"UserData":{"LastPlayedDate":"2026-12-18T20:00:00.1234567Z"}}`,
						jfEpisode, strings.ToUpper(jfSeries[:8])+"-"+jfSeries[8:12]+"-"+jfSeries[12:16]+"-"+jfSeries[16:20]+"-"+jfSeries[20:]),
					fmt.Sprintf(`{"Id":%q,"Type":"Movie","Name":"Heat","ProductionYear":1995,"UserData":{"LastPlayedDate":"2026-12-18T19:00:00Z"}}`, jfMovie),
				)))
			case jfUserAlex:
				w.Write([]byte(jfItems(
					fmt.Sprintf(`{"Id":%q,"Type":"Movie","Name":"Heat","ProductionYear":1995,"UserData":{"LastPlayedDate":"2026-12-18T21:00:00Z"}}`, jfMovie),
				)))
			default:
				w.Write([]byte(jfItems()))
			}
		case "/Items/Latest":
			f.latest = append(f.latest, q.Get("userId"))
			fmt.Fprintf(w, `[
			 {"Id":%q,"Type":"Season","Name":"Season 2","SeriesName":"Severance","SeriesId":%q,"SeriesPrimaryImageTag":"t","IndexNumber":2,"ChildCount":3,"DateCreated":"2026-12-17T10:00:00Z"},
			 {"Id":%q,"Type":"Movie","Name":"Dune","ProductionYear":2021,"DateCreated":"2026-12-16T10:00:00Z"},
			 {"Id":"not-hex","Type":"Movie","Name":"Odd","DateCreated":"2026-12-15T10:00:00Z"},
			 {"Id":%q,"Type":"Series","Name":"Andor","ChildCount":4,"DateCreated":"2020-01-01T10:00:00Z","DateLastMediaAdded":"2026-12-18T10:00:00Z"}]`,
				jfSeason, jfSeries, jfDune, jfShow)
		default:
			if strings.HasPrefix(r.URL.Path, "/Items/") && strings.HasSuffix(r.URL.Path, "/Images/Primary") {
				f.lastW = r.URL.Path + "?" + q.Get("maxWidth")
				w.Header().Set("Content-Type", "image/jpeg")
				w.Write([]byte("\xff\xd8\xffjpeg"))
				return
			}
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func jfHarness(t *testing.T, f *fakeJellyfinServer) *harness {
	t.Helper()
	h := newHarness(t, config.Config{})
	if w, _ := h.do(t, "PUT", "/api/integrations/jellyfin", map[string]any{"url": f.URL, "token": jfKey}); w.Code != 200 {
		t.Fatalf("put: %d %s", w.Code, w.Body)
	}
	return h
}

func TestJellyfinSettingsStatusTest(t *testing.T) {
	f := newFakeJellyfin(t)
	h := newHarness(t, config.Config{})

	if _, out := h.do(t, "GET", "/api/integrations", nil); out["jellyfin"].(map[string]any)["configured"] != false {
		t.Fatalf("jellyfin configured from nothing: %v", out["jellyfin"])
	}
	for _, bad := range []string{"short", "has space 0123456789", "0123456789abcdef-0123456789abcdef", strings.Repeat("a", 129)} {
		if w, _ := h.do(t, "PUT", "/api/integrations/jellyfin", map[string]any{"url": f.URL, "token": bad}); w.Code != 400 {
			t.Errorf("malformed key %q accepted: %d", bad, w.Code)
		}
	}
	w, out := h.do(t, "PUT", "/api/integrations/jellyfin", map[string]any{"url": f.URL, "token": jfKey})
	if w.Code != 200 || out["available"] != true || out["hasToken"] != true || out["configured"] != true || out["enabled"] != true || out["version"] != "10.11.5" {
		t.Fatalf("put: %d %s", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), jfKey) {
		t.Fatal("key returned")
	}
	var raw mediaSettings
	if ok, _ := h.st.Get(t.Context(), keyJellyfin, &raw); !ok || raw.URL != f.URL || raw.TokenSealed == "" || strings.Contains(raw.TokenSealed, jfKey) {
		t.Fatalf("key not sealed: %+v", raw)
	}
	// PUT without a key keeps it for the same server.
	if _, out := h.do(t, "PUT", "/api/integrations/jellyfin", map[string]any{"url": f.URL + "/"}); out["hasToken"] != true || out["available"] != true {
		t.Fatalf("keep key: %v", out)
	}
	w, out = h.do(t, "GET", "/api/integrations", nil)
	if j, ok := out["jellyfin"].(map[string]any); !ok || j["available"] != true || strings.Contains(w.Body.String(), jfKey) {
		t.Fatalf("status: %s", w.Body)
	}
	if c := capability(t, h.s.Jellyfin()); c["available"] != true || c["configured"] != true || c["version"] != "10.11.5" {
		t.Fatalf("capability %v", c)
	}

	// test: the saved key and a wrong one
	if _, out := h.do(t, "POST", "/api/integrations/jellyfin/test", nil); out["ok"] != true || out["version"] != "10.11.5" {
		t.Fatalf("test saved: %v", out)
	}
	w, out = h.do(t, "POST", "/api/integrations/jellyfin/test", map[string]any{"url": f.URL, "token": "wrongkey0123456789abcdef"})
	if w.Code != 200 || out["ok"] != false || out["error"] != "Jellyfin rejected the API key" {
		t.Fatalf("test bad key: %d %v", w.Code, out)
	}
	if strings.Contains(w.Body.String(), jfKey) {
		t.Fatal("key in test answer")
	}

	// A wrong saved key shows in the status.
	h.do(t, "PUT", "/api/integrations/jellyfin", map[string]any{"url": f.URL, "token": "ffffffffffffffffffffffffffffffff"})
	if _, out := h.do(t, "GET", "/api/integrations?refresh=1", nil); out["jellyfin"].(map[string]any)["error"] != "Jellyfin rejected the API key" {
		t.Fatalf("status with wrong key: %v", out["jellyfin"])
	}
	if w, out := h.do(t, "GET", "/api/media/activity?provider=jellyfin", nil); w.Code != 502 || out["code"] != "upstream_unauthorized" {
		t.Fatalf("activity with wrong key: %d %v", w.Code, out)
	}

	// clearing the URL unconfigures; audit never holds the key
	h.do(t, "PUT", "/api/integrations/jellyfin", map[string]any{"url": ""})
	if _, out := h.do(t, "GET", "/api/integrations", nil); out["jellyfin"].(map[string]any)["configured"] != false {
		t.Fatal("jellyfin should be unconfigured")
	}
	assertAuditClean(t, h, "jellyfin", jfKey)
}

func TestJellyfinConfigSeed(t *testing.T) {
	f := newFakeJellyfin(t)
	cfg := config.Config{}
	cfg.Integrations.Jellyfin = config.Jellyfin{URL: f.URL + "/", APIKey: " " + jfKey + " "}
	h := newHarness(t, cfg)
	w, out := h.do(t, "GET", "/api/integrations", nil)
	j := out["jellyfin"].(map[string]any)
	if j["url"] != f.URL || j["hasToken"] != true || j["available"] != true || strings.Contains(w.Body.String(), jfKey) {
		t.Fatalf("seeded status %v", j)
	}
	var raw mediaSettings
	if ok, _ := h.st.Get(t.Context(), keyJellyfin, &raw); !ok || raw.TokenSealed == "" || strings.Contains(raw.TokenSealed, jfKey) {
		t.Fatalf("seeded store %+v", raw)
	}

	// Stored settings win over the config file on the next start.
	h.do(t, "PUT", "/api/integrations/jellyfin", map[string]any{"url": "http://10.0.0.1:8096"})
	s2 := New(cfg, h.st, events.NewHub(), audit.New(h.st, httpx.NewProxyTrust(nil)))
	if st := s2.savedMedia(jellyfinMedia); st.URL != "http://10.0.0.1:8096" || st.TokenSealed != "" {
		t.Fatalf("config overrode stored settings: %+v", st)
	}

	// A malformed key is ignored; the address is still seeded.
	cfg.Integrations.Jellyfin.APIKey = "not a key"
	h3 := newHarness(t, cfg)
	if st := h3.s.savedMedia(jellyfinMedia); st.URL != f.URL || st.TokenSealed != "" {
		t.Fatalf("malformed key seeded: %+v", st)
	}
	// No URL: nothing stored.
	h4 := newHarness(t, config.Config{})
	if ok, _ := h4.st.Get(t.Context(), keyJellyfin, &raw); ok {
		t.Fatal("settings stored without config")
	}
}

func TestJellyfinActivity(t *testing.T) {
	f := newFakeJellyfin(t)
	h := jfHarness(t, f)
	f.reset()

	w, out := h.do(t, "GET", "/api/media/activity", nil)
	if w.Code != 200 || strings.Contains(w.Body.String(), jfKey) {
		t.Fatalf("activity: %d %s", w.Code, w.Body)
	}
	if out["errors"] != nil {
		t.Fatalf("errors %v", out["errors"])
	}
	// one request for each list plus one history per enabled user
	if f.count("/Sessions") != 1 || f.count("/Users") != 1 || f.count("/Items") != 2 || f.count("/Items/Latest") != 1 || f.total() != 5 {
		t.Fatalf("requests %v", f.calls)
	}
	if slices.Contains(f.history, jfUserGuest) || len(f.history) != 2 {
		t.Fatalf("history users %v", f.history)
	}
	if !slices.Equal(f.latest, []string{jfUserAlex}) {
		t.Fatalf("recent asked as %v, want the enabled admin", f.latest)
	}

	ss := out["sessions"].([]any)
	if len(ss) != 2 {
		t.Fatalf("sessions %v", ss)
	}
	ep, mv := ss[0].(map[string]any), ss[1].(map[string]any)
	want := map[string]any{
		"provider": "jellyfin", "sessionKey": "jellyfin:sessep:" + jfEpisode, "itemKey": "jellyfin:" + jfEpisode, "showKey": "jellyfin:" + jfSeries,
		"type": "episode", "title": "Who Is Alive?", "grandparentTitle": "Severance", "parentTitle": "Season 2",
		"parentIndex": float64(2), "index": float64(3), "viewOffset": float64(600000), "duration": float64(3000000),
		"user": "kushal", "player": "Firefox", "product": "Jellyfin Web", "state": "playing", "local": true,
		"decision": "directplay", "thumb": "/Items/" + jfSeries + "/Images/Primary",
	}
	for k, v := range want {
		if ep[k] != v {
			t.Errorf("episode session %s = %v, want %v", k, ep[k], v)
		}
	}
	if mv["state"] != "paused" || mv["decision"] != "transcode" || mv["local"] != false || mv["type"] != "movie" || mv["year"] != float64(1995) ||
		mv["showKey"] != nil || mv["sessionKey"] != "jellyfin:sessmovie:"+jfMovie || mv["viewOffset"] != float64(1000) || mv["duration"] != float64(6000) {
		t.Fatalf("movie session %v", mv)
	}

	// history: both users merged newest first, the same movie twice
	hist := out["history"].([]any)
	var keys, users []string
	for _, x := range hist {
		m := x.(map[string]any)
		keys = append(keys, m["key"].(string))
		users = append(users, m["user"].(string))
		if m["provider"] != "jellyfin" {
			t.Fatalf("history provider %v", m)
		}
	}
	wantKeys := []string{"jellyfin:" + jfUserAlex + ":" + jfMovie, "jellyfin:" + jfUserKushal + ":" + jfEpisode, "jellyfin:" + jfUserKushal + ":" + jfMovie}
	if !slices.Equal(keys, wantKeys) || !slices.Equal(users, []string{"alex", "kushal", "kushal"}) {
		t.Fatalf("history keys %v users %v", keys, users)
	}
	e := hist[1].(map[string]any)
	// The series id arrives in dashed upper case and is normalised.
	if e["type"] != "episode" || e["grandparentTitle"] != "Severance" || e["at"] != float64(time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC).Unix()) ||
		e["thumb"] != "/Items/"+jfSeries+"/Images/Primary" {
		t.Fatalf("history episode %v", e)
	}

	// recent: a show long in the library with new episodes (dated by its
	// newest addition), the season with its episode count, the movie, an
	// odd id without a poster
	rec := out["recent"].([]any)
	if len(rec) != 4 {
		t.Fatalf("recent %v", rec)
	}
	show, season, dune, odd := rec[0].(map[string]any), rec[1].(map[string]any), rec[2].(map[string]any), rec[3].(map[string]any)
	if show["type"] != "show" || show["key"] != "jellyfin:"+jfShow || show["leafCount"] != float64(4) ||
		show["at"] != float64(time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC).Unix()) {
		t.Fatalf("recent show %v", show)
	}
	if season["type"] != "season" || season["parentTitle"] != "Severance" || season["leafCount"] != float64(3) || season["key"] != "jellyfin:"+jfSeason ||
		season["thumb"] != "/Items/"+jfSeries+"/Images/Primary" || season["at"] != float64(time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC).Unix()) {
		t.Fatalf("recent season %v", season)
	}
	if dune["type"] != "movie" || dune["thumb"] != "/Items/"+jfDune+"/Images/Primary" || dune["user"] != nil {
		t.Fatalf("recent movie %v", dune)
	}
	if odd["thumb"] != nil {
		t.Fatalf("thumb for a malformed id: %v", odd)
	}
	if out["webUrls"] != nil {
		t.Fatalf("loopback web link offered: %v", out["webUrls"])
	}

	// cached: a second page load asks nothing; the user list outlives it
	h.do(t, "GET", "/api/media/activity", nil)
	if f.total() != 5 {
		t.Fatalf("activity not cached: %v", f.calls)
	}
	start := time.Now()
	h.s.now = func() time.Time { return start.Add(mediaActivityTTL + time.Second) }
	h.do(t, "GET", "/api/media/activity", nil)
	if f.count("/Users") != 1 || f.count("/Sessions") != 2 {
		t.Fatalf("user list not cached: %v", f.calls)
	}
	h.s.now = func() time.Time { return start.Add(mediaUsersTTL + time.Minute) }
	h.do(t, "GET", "/api/media/activity", nil)
	if f.count("/Users") != 2 {
		t.Fatalf("user list not refreshed: %v", f.calls)
	}

	// posters through the proxy; anything off the allowlist never leaves
	before := f.total()
	for _, bad := range []string{
		"/Items/" + strings.ToUpper(jfMovie) + "/Images/Primary", "/Items/" + jfMovie + "/Images/Backdrop", "/Items/" + jfMovie[:31] + "/Images/Primary",
		"/Items/" + jfMovie + "/Images/Primary?x=1", "/Items/../System/Info", "http://evil/Items/" + jfMovie + "/Images/Primary",
		"/library/metadata/1/thumb",
	} {
		if w, _ := h.do(t, "GET", "/api/media/thumb?provider=jellyfin&path="+strings.ReplaceAll(bad, "?", "%3F"), nil); w.Code != 400 {
			t.Errorf("bad path %q: %d", bad, w.Code)
		}
	}
	if f.total() != before {
		t.Fatal("bad path reached Jellyfin")
	}
	w, _ = h.do(t, "GET", "/api/media/thumb?provider=jellyfin&path=/Items/"+jfSeries+"/Images/Primary&w=100", nil)
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/jpeg" || f.lastW != "/Items/"+jfSeries+"/Images/Primary?120" {
		t.Fatalf("thumb: %d %v %q", w.Code, w.Header(), f.lastW)
	}

	// a ranged request is fetched afresh, with the same users
	f.reset()
	w, out = h.do(t, "GET", "/api/media/activity?provider=jellyfin&limit=2&from=2026-12-18T19:30:00Z", nil)
	if w.Code != 200 {
		t.Fatalf("ranged: %d %s", w.Code, w.Body)
	}
	if hist := out["history"].([]any); len(hist) != 2 || f.count("/Users") != 0 {
		t.Fatalf("ranged history %v (calls %v)", hist, f.calls)
	}
}

// jfUserList returns n enabled users named u0, u1...
func jfUserList(n int) string {
	type policy struct {
		IsAdministrator, IsDisabled bool
	}
	var list []map[string]any
	for i := range n {
		list = append(list, map[string]any{"Id": fmt.Sprintf("%032x", i+1), "Name": fmt.Sprintf("u%d", i), "Policy": policy{}})
	}
	b, _ := json.Marshal(list)
	return string(b)
}

func TestJellyfinUsersCap(t *testing.T) {
	f := newFakeJellyfin(t)
	f.users = jfUserList(30)
	h := jfHarness(t, f)
	f.reset()
	w, out := h.do(t, "GET", "/api/media/activity", nil)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	// the first 25 in list order, each once
	got := slices.Sorted(slices.Values(f.history))
	var want []string
	for i := range 25 {
		want = append(want, fmt.Sprintf("%032x", i+1))
	}
	if !slices.Equal(got, want) {
		t.Fatalf("history asked for %d users: %v", len(got), got)
	}
	if f.total() > 25+3 {
		t.Fatalf("%d requests for 25 users", f.total())
	}
	// No admin: recent is asked as the first enabled user.
	if !slices.Equal(f.latest, []string{fmt.Sprintf("%032x", 1)}) {
		t.Fatalf("recent asked as %v", f.latest)
	}
	// The cap is a note, not a failure.
	notes, _ := out["notes"].(map[string]any)
	if msg, _ := notes["jellyfin.history"].(string); !strings.Contains(msg, "25") || !strings.Contains(msg, "30") || len(notes) != 1 {
		t.Fatalf("cap not noted: %v", out["notes"])
	}
	if out["errors"] != nil {
		t.Fatalf("errors %v", out["errors"])
	}
	if len(out["history"].([]any)) != 0 {
		t.Fatalf("history %v", out["history"])
	}
}

// Items are labelled as Plex labels them: a track's artist and album, an
// album's artist, an episode's show and season.
func TestJellyfinItemLabels(t *testing.T) {
	for _, c := range []struct {
		it                 jellyfin.Item
		typ, parent, grand string
	}{
		{jellyfin.Item{Type: "Audio", Name: "Come Together", Album: "Abbey Road", AlbumArtist: "The Beatles"}, "track", "Abbey Road", "The Beatles"},
		{jellyfin.Item{Type: "MusicAlbum", Name: "Revolver", AlbumArtist: "The Beatles"}, "album", "The Beatles", ""},
		{jellyfin.Item{Type: "Episode", Name: "Pilot", SeriesName: "Severance", SeasonName: "Season 1"}, "episode", "Season 1", "Severance"},
		{jellyfin.Item{Type: "Season", Name: "Season 2", SeriesName: "Severance"}, "season", "Severance", ""},
		{jellyfin.Item{Type: "Movie", Name: "Heat"}, "movie", "", ""},
	} {
		v := jellyfinItem(c.it, "k", time.Time{})
		if v.Type != c.typ || v.ParentTitle != c.parent || v.GrandparentTitle != c.grand || v.Title != c.it.Name {
			t.Errorf("%s: %+v", c.it.Type, v)
		}
		s := jellyfinSession(jellyfin.Session{Item: c.it})
		if s.Type != c.typ || s.ParentTitle != c.parent || s.GrandparentTitle != c.grand {
			t.Errorf("session %s: %+v", c.it.Type, s)
		}
	}
}

// Jellyfin sends ids dashed or upper case from some endpoints; keys built
// from them are the same either way.
func TestJellyfinKeyNormalised(t *testing.T) {
	dashed := "5EAA0000-0000-0000-0000-000000000001"
	if got := jellyfinKey(dashed); got != "jellyfin:"+jfSeries {
		t.Errorf("jellyfinKey(%q) = %q", dashed, got)
	}
	if got := jellyfinKey("1111-1111", "E0000000"); got != "jellyfin:11111111:e0000000" {
		t.Errorf("two ids = %q", got)
	}
	if got := jellyfinKey("abc", ""); got != "" {
		t.Errorf("with an empty id = %q, want empty", got)
	}
}

// One user's history failing is reported while the other's still shows.
func TestJellyfinHistoryPartialFailure(t *testing.T) {
	f := newFakeJellyfin(t)
	f.failHistory = jfUserKushal
	h := jfHarness(t, f)
	w, out := h.do(t, "GET", "/api/media/activity?provider=jellyfin", nil)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if errs := out["errors"].(map[string]any); errs["jellyfin.history"] != "Could not read the history of 1 user." || len(errs) != 1 {
		t.Fatalf("errors %v", out["errors"])
	}
	hist := out["history"].([]any)
	if len(hist) != 1 || hist[0].(map[string]any)["user"] != "alex" {
		t.Fatalf("history %v", hist)
	}
}

func TestJellyfinNoUsers(t *testing.T) {
	f := newFakeJellyfin(t)
	f.users = `[]`
	h := jfHarness(t, f)
	f.reset()
	w, out := h.do(t, "GET", "/api/media/activity", nil)
	if w.Code != 200 || out["errors"] != nil {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if len(out["history"].([]any)) != 0 || len(out["recent"].([]any)) != 0 || len(out["sessions"].([]any)) != 2 {
		t.Fatalf("lists %v", out)
	}
	if f.count("/Items") != 0 || f.count("/Items/Latest") != 0 {
		t.Fatalf("item queries without users: %v", f.calls)
	}
}

func TestBothProvidersMerged(t *testing.T) {
	fp, fj := newFakePlex(t), newFakeJellyfin(t)
	h := jfHarness(t, fj)
	if w, _ := h.do(t, "PUT", "/api/integrations/plex", map[string]any{"url": fp.URL, "token": plexTok}); w.Code != 200 {
		t.Fatalf("put plex: %d %s", w.Code, w.Body)
	}
	if c := capability(t, h.s.Media()); c["available"] != true || !slices.Equal(c["providers"].([]string), []string{"plex", "jellyfin"}) {
		t.Fatalf("media capability %v", c)
	}
	w, out := h.do(t, "GET", "/api/media/activity", nil)
	if w.Code != 200 || strings.Contains(w.Body.String(), jfKey) || strings.Contains(w.Body.String(), plexTok) {
		t.Fatalf("activity: %d %s", w.Code, w.Body)
	}
	byProvider := map[string]int{}
	for _, sec := range []string{"sessions", "history", "recent"} {
		for _, x := range out[sec].([]any) {
			m := x.(map[string]any)
			p, _ := m["provider"].(string)
			byProvider[p+"."+sec]++
			key, _ := m["key"].(string)
			if sec == "sessions" {
				key, _ = m["itemKey"].(string)
			}
			if key != "" && !strings.HasPrefix(key, p+":") {
				t.Errorf("%s key %q not namespaced by %q", sec, key, p)
			}
		}
	}
	if byProvider["plex.sessions"] != 2 || byProvider["jellyfin.sessions"] != 2 || byProvider["plex.history"] != 1 || byProvider["jellyfin.history"] != 3 ||
		byProvider["jellyfin.recent"] != 4 {
		t.Fatalf("merged counts %v", byProvider)
	}
	// Plex's failing recent list is Plex's error only.
	if errs := out["errors"].(map[string]any); len(errs) != 1 || errs["plex.recent"] == nil {
		t.Fatalf("errors %v", errs)
	}

	// A wrong Jellyfin key leaves Plex's data and Jellyfin's own wording.
	sealed, _ := h.st.Seal("ffffffffffffffffffffffffffffffff")
	h.s.mu.Lock()
	h.s.jf.TokenSealed = sealed
	h.s.mu.Unlock()
	h.s.mediaAct = mediaCache{}
	_, out = h.do(t, "GET", "/api/media/activity", nil)
	errs := out["errors"].(map[string]any)
	for _, sec := range []string{"sessions", "history", "recent"} {
		if errs["jellyfin."+sec] != "Jellyfin rejected the API key" {
			t.Fatalf("%s: %v", sec, errs)
		}
	}
	if len(out["sessions"].([]any)) != 2 {
		t.Fatalf("plex sessions lost: %v", out["sessions"])
	}
}

func TestWebURL(t *testing.T) {
	for in, want := range map[string]string{
		"http://10.0.0.100:32400/": "http://10.0.0.100:32400/web/index.html",
		"http://10.0.0.100:8096":   "http://10.0.0.100:8096/web/index.html",
		"http://localhost:8096":    "",
		"http://127.0.0.1:8096":    "",
		"http://[::1]:8096":        "",
	} {
		if got := webURL(in); got != want {
			t.Errorf("webURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestJellyfinSessionKeyPerPlayback(t *testing.T) {
	h := newHarness(t, config.Config{})
	c, err := notify.New(h.st, events.NewHub(), func(time.Time) time.Time { return time.Time{} })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	ctx := context.Background()
	session := func(item jellyfin.Item) notify.Stream {
		return toStreams([]MediaSession{jellyfinSession(jellyfin.Session{ID: "Dev-1", UserName: "alex", DeviceName: "TV", Item: item})})[0]
	}
	row := func() notify.Active {
		t.Helper()
		snap, err := c.Snapshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range snap.Active {
			if a.Category == notify.StreamStarted {
				return a
			}
		}
		t.Fatalf("no stream row in %+v", snap.Active)
		return notify.Active{}
	}
	ep := func(id string, n int) jellyfin.Item {
		return jellyfin.Item{ID: id, Type: "Episode", Name: "Ep", SeriesName: "Severance", SeriesID: jfSeries, ParentIndex: 2, Index: n}
	}

	c.SetStreams(ctx, nil) // baseline
	heat := session(jellyfin.Item{ID: jfMovie, Type: "Movie", Name: "Heat"})
	dune := session(jellyfin.Item{ID: jfDune, Type: "Movie", Name: "Dune"})
	if heat.SessionKey == dune.SessionKey {
		t.Fatalf("two titles on one device share the key %q", heat.SessionKey)
	}
	if want := "jellyfin:dev1:" + jfMovie; heat.SessionKey != want {
		t.Fatalf("session key %q, want %q", heat.SessionKey, want)
	}
	c.SetStreams(ctx, []notify.Stream{heat})
	first := row()
	time.Sleep(5 * time.Millisecond)
	c.SetStreams(ctx, []notify.Stream{dune})
	if r := row(); r.ID == first.ID || !r.StartedAt.After(first.StartedAt) {
		t.Fatalf("another movie on the same device carried on %+v (was %+v)", r, first)
	}

	c.SetStreams(ctx, nil)
	e1, e2 := session(ep("e0000000000000000000000000000001", 1)), session(ep("e0000000000000000000000000000002", 2))
	if e1.SessionKey == e2.SessionKey || e1.ShowKey == "" || e1.ShowKey != e2.ShowKey {
		t.Fatalf("episodes: %+v %+v", e1, e2)
	}
	c.SetStreams(ctx, []notify.Stream{e1})
	first = row()
	time.Sleep(5 * time.Millisecond)
	c.SetStreams(ctx, []notify.Stream{e2})
	if r := row(); !r.StartedAt.Equal(first.StartedAt) {
		t.Fatalf("next episode restarted the stream: %v, was %v", r.StartedAt, first.StartedAt)
	}
}

// Test and Save do not report success for an Emby server.
func TestJellyfinTestRejectsEmby(t *testing.T) {
	emby := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/System/Info/Public":
			w.Write([]byte(`{"Id":"e1","Version":"4.8.10.0","ProductName":"Emby Server"}`))
		default:
			w.Write([]byte(`{"Version":"4.8.10.0"}`))
		}
	}))
	t.Cleanup(emby.Close)
	h := newHarness(t, config.Config{})
	w, out := h.do(t, "POST", "/api/integrations/jellyfin/test", map[string]any{"url": emby.URL, "token": jfKey})
	if w.Code != 200 || out["ok"] != false || out["error"] != "That server is not Jellyfin" {
		t.Fatalf("test Emby: %d %v", w.Code, out)
	}
	if _, out := h.do(t, "PUT", "/api/integrations/jellyfin", map[string]any{"url": emby.URL, "token": jfKey}); out["available"] != false || out["error"] != "That server is not Jellyfin" {
		t.Fatalf("save Emby: %v", out)
	}
}
