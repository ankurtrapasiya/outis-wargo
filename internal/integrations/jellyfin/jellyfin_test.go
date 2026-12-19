// SPDX-License-Identifier: AGPL-3.0-only

package jellyfin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const tok = "secret-key-123"

func newServer(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return New(srv.URL+"/", tok)
}

func TestCheck(t *testing.T) {
	c := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/System/Info/Public":
			if r.Header.Get("Authorization") != "" {
				t.Error("public call sent the token")
			}
			fmt.Fprint(w, `{"Id":"abc","Version":"10.9.11","ProductName":"Jellyfin Server"}`)
		case "/System/Info":
			if r.Header.Get("Authorization") != `MediaBrowser Token="`+tok+`"` {
				w.WriteHeader(401)
				return
			}
			fmt.Fprint(w, `{"Version":"10.9.11"}`)
		}
	})
	v, err := c.Identity(context.Background())
	if err != nil || v != "10.9.11" {
		t.Fatalf("identity %q %v", v, err)
	}
	if v, err := c.Check(context.Background()); err != nil || v != "10.9.11" {
		t.Fatalf("check %q %v", v, err)
	}
	c.Token = "bad"
	v, err = c.Check(context.Background())
	if !errors.Is(err, ErrUnauthorized) || v != "10.9.11" {
		t.Fatalf("bad token: %q %v", v, err)
	}
}

func TestIdentityNotJellyfin(t *testing.T) {
	for name, body := range map[string]string{
		"other":      `{}`,
		"emby":       `{"Id":"abc","Version":"4.8.10.0","ProductName":"Emby Server"}`,
		"no product": `{"Id":"abc","Version":"10.9.11"}`,
	} {
		c := newServer(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) })
		if _, err := c.Identity(context.Background()); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
}

func TestSessions(t *testing.T) {
	c := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/Sessions" {
			t.Errorf("path %s", r.URL.Path)
		}
		fmt.Fprint(w, `[
{"Id":"idle","UserName":"bob","Client":"Web"},
{"Id":"s1","UserName":"ann","Client":"Jellyfin Web","DeviceName":"Firefox","RemoteEndPoint":"192.168.1.20",
 "PlayState":{"PositionTicks":6000000000,"IsPaused":true,"PlayMethod":"Transcode"},
 "NowPlayingItem":{"Id":"e1","Type":"Episode","Name":"Pilot","SeriesName":"Show","SeriesId":"sh1","SeasonName":"Season 1",
  "ParentIndexNumber":1,"IndexNumber":2,"RunTimeTicks":27000000000}},
{"Id":"s2","UserName":"cy","RemoteEndPoint":"[2001:db8::1]:5555",
 "PlayState":{"PlayMethod":"DirectPlay"},"NowPlayingItem":{"Id":"m1","Type":"Movie","Name":"Film"}}]`)
	})
	got, err := c.Sessions(context.Background())
	if err != nil || len(got) != 2 {
		t.Fatalf("%v %+v", err, got)
	}
	s := got[0]
	if s.ID != "s1" || !s.Paused || !s.Local || s.PlayMethod != "Transcode" || s.PositionTicks != 6000000000 ||
		s.RunTimeTicks != 27000000000 || s.Item.SeriesName != "Show" || s.Item.ParentIndex != 1 || s.Item.Index != 2 || s.Item.SeriesID != "sh1" {
		t.Fatalf("%+v", s)
	}
	if got[1].Paused || got[1].Local || got[1].PlayMethod != "DirectPlay" {
		t.Fatalf("%+v", got[1])
	}
}

func TestUsers(t *testing.T) {
	c := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/Users" || r.URL.Query().Get("isDisabled") != "false" {
			t.Errorf("url %s", r.URL)
		}
		fmt.Fprint(w, `[{"Id":"u1","Name":"ann","Policy":{"IsAdministrator":true,"IsDisabled":false}},
{"Id":"u2","Name":"bob","Policy":{"IsDisabled":true}}]`)
	})
	got, err := c.Users(context.Background())
	if err != nil || len(got) != 2 {
		t.Fatalf("%v %+v", err, got)
	}
	if got[0] != (User{ID: "u1", Name: "ann", Admin: true}) || got[1] != (User{ID: "u2", Name: "bob", Disabled: true}) {
		t.Fatalf("%+v", got)
	}
}

// itemPage renders n items starting at start, each one hour apart going
// back from base, in the field named by kind ("played" or "added").
func itemPage(kind string, base time.Time, start, n int) string {
	var parts []string
	for i := start; i < start+n; i++ {
		ts := base.Add(-time.Duration(i) * time.Hour).Format("2006-01-02T15:04:05.0000000Z07:00")
		if kind == "played" {
			parts = append(parts, fmt.Sprintf(`{"Id":"i%d","Type":"Movie","Name":"M%d","UserData":{"LastPlayedDate":%q}}`, i, i, ts))
		} else {
			parts = append(parts, fmt.Sprintf(`{"Id":"i%d","Type":"Movie","Name":"M%d","DateCreated":%q}`, i, i, ts))
		}
	}
	return `{"Items":[` + strings.Join(parts, ",") + `]}`
}

func pagedServer(t *testing.T, kind string, base time.Time, total int, mu *sync.Mutex, pages *int) *Client {
	return newServer(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		var start, limit int
		fmt.Sscan(q.Get("startIndex"), &start)
		fmt.Sscan(q.Get("limit"), &limit)
		mu.Lock()
		*pages++
		mu.Unlock()
		n := min(limit, total-start)
		if n < 0 {
			n = 0
		}
		fmt.Fprint(w, itemPage(kind, base, start, n))
	})
}

func TestHistory(t *testing.T) {
	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	var seen string
	c := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		seen = r.URL.Path
		q := r.URL.Query()
		for k, v := range map[string]string{
			"userId": "u1", "isPlayed": "true", "sortBy": "DatePlayed", "sortOrder": "Descending",
			"includeItemTypes": "Movie,Episode,Audio", "enableUserData": "true",
		} {
			if q.Get(k) != v {
				t.Errorf("%s=%q want %q", k, q.Get(k), v)
			}
		}
		fmt.Fprint(w, itemPage("played", base, 0, 5))
	})
	got, trunc, err := c.History(context.Background(), "u1", 3, time.Time{}, time.Time{})
	if err != nil || trunc || len(got) != 3 || seen != "/Items" {
		t.Fatalf("%v %v %d %s", err, trunc, len(got), seen)
	}
	if !got[0].PlayedAt.Equal(base) || got[0].ID != "i0" {
		t.Fatalf("%+v", got[0])
	}

	// Window: items 1h..3h before base (indexes 1..3) across paged results.
	var mu sync.Mutex
	pages := 0
	c = pagedServer(t, "played", base, 450, &mu, &pages)
	from, to := base.Add(-3*time.Hour), base.Add(-1*time.Hour)
	got, trunc, err = c.History(context.Background(), "u1", 50, from, to)
	if err != nil || trunc || len(got) != 3 || got[0].ID != "i1" || got[2].ID != "i3" {
		t.Fatalf("window: %v %v %+v", err, trunc, got)
	}
	if pages != 2 { // page 2 is wholly before the window, which ends the search
		t.Fatalf("pages %d", pages)
	}

	// Window reaching far back: pages until the cap and reports truncation.
	c = pagedServer(t, "played", base, 5000, &mu, &pages)
	pages = 0
	got, trunc, err = c.History(context.Background(), "u1", 5000, base.Add(-10000*time.Hour), time.Time{})
	if err != nil || !trunc || len(got) != maxPages*pageSize || pages != maxPages {
		t.Fatalf("cap: %v %v len %d pages %d", err, trunc, len(got), pages)
	}
}

func TestRecent(t *testing.T) {
	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	c := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/Items/Latest" {
			t.Errorf("path %s", r.URL.Path)
		}
		q := r.URL.Query()
		if q.Get("groupItems") != "true" || q.Get("userId") != "u1" || q.Get("limit") != "4" {
			t.Errorf("query %s", r.URL.RawQuery)
		}
		fmt.Fprint(w, `[{"Id":"se1","Type":"Season","Name":"Season 1","SeriesName":"Show","ChildCount":6,"DateCreated":"2026-12-01T10:00:00.1234567Z"}]`)
	})
	got, trunc, err := c.Recent(context.Background(), "u1", 4, time.Time{}, time.Time{})
	if err != nil || trunc || len(got) != 1 || got[0].ChildCount != 6 || got[0].AddedAt.Hour() != 10 {
		t.Fatalf("%v %v %+v", err, trunc, got)
	}

	var mu sync.Mutex
	pages := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/Items" || q.Get("sortBy") != "DateCreated" || q.Get("sortOrder") != "Descending" {
			t.Errorf("url %s", r.URL)
		}
		var start, limit int
		fmt.Sscan(q.Get("startIndex"), &start)
		fmt.Sscan(q.Get("limit"), &limit)
		mu.Lock()
		pages++
		mu.Unlock()
		fmt.Fprint(w, itemPage("added", base, start, limit))
	}))
	defer srv.Close()
	c = New(srv.URL, tok)
	got, trunc, err = c.Recent(context.Background(), "u1", 2, base.Add(-5*time.Hour), base.Add(-1*time.Hour))
	if err != nil || trunc || len(got) != 2 || got[0].ID != "i1" || got[1].ID != "i2" {
		t.Fatalf("window: %v %v %+v", err, trunc, got)
	}
	pages = 0
	got, trunc, err = c.Recent(context.Background(), "u1", 5000, base.Add(-100000*time.Hour), time.Time{})
	if err != nil || !trunc || len(got) != maxPages*pageSize || pages != maxPages {
		t.Fatalf("cap: %v %v len %d pages %d", err, trunc, len(got), pages)
	}
}

// Album and AlbumArtist are base fields of an item (no fields= needed).
func TestAlbumFieldsDecoded(t *testing.T) {
	c := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"Id":"t1","Type":"Audio","Name":"Song","Album":"Abbey Road","AlbumArtist":"The Beatles","AlbumId":"a1","AlbumPrimaryImageTag":"u"},
 {"Id":"a2","Type":"MusicAlbum","Name":"Revolver","AlbumArtist":"The Beatles"},
 {"Id":"e1","Type":"Episode","Name":"Pilot","SeriesId":"s","SeriesPrimaryImageTag":"t"}]`)
	})
	got, _, err := c.Recent(context.Background(), "u1", 4, time.Time{}, time.Time{})
	if err != nil || len(got) != 3 {
		t.Fatalf("%v %+v", err, got)
	}
	if got[0].Album != "Abbey Road" || got[0].AlbumArtist != "The Beatles" || got[1].AlbumArtist != "The Beatles" || got[1].Album != "" {
		t.Fatalf("%+v", got)
	}
	// The image fields behind Poster are decoded too.
	if got[0].AlbumID != "a1" || got[0].AlbumPrimaryImageTag != "u" || got[0].Poster() != "a1" ||
		got[2].SeriesPrimaryImageTag != "t" || got[2].Poster() != "s" {
		t.Fatalf("poster fields %+v", got)
	}
}

func TestPhoto(t *testing.T) {
	c := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/Items/abc/Images/Primary" || r.URL.Query().Get("maxWidth") != "300" {
			t.Errorf("url %s", r.URL)
		}
		switch r.Header.Get("X-Case") {
		case "html":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, "<html>")
		case "big":
			w.Header().Set("Content-Type", "image/jpeg")
			w.Write(make([]byte, MaxPhoto+1))
		default:
			w.Header().Set("Content-Type", "image/jpeg; charset=x")
			fmt.Fprint(w, "JPEG")
		}
	})
	b, ct, err := c.Photo(context.Background(), "abc", 300)
	if err != nil || string(b) != "JPEG" || ct != "image/jpeg" {
		t.Fatalf("%q %q %v", b, ct, err)
	}
	c.HTTP.Transport = headerRT{"X-Case", "html"}
	if _, _, err := c.Photo(context.Background(), "abc", 300); !errors.Is(err, ErrNotImage) {
		t.Fatalf("html: %v", err)
	}
	c.HTTP.Transport = headerRT{"X-Case", "big"}
	if _, _, err := c.Photo(context.Background(), "abc", 300); err == nil {
		t.Fatal("oversize image accepted")
	}
}

type headerRT struct{ k, v string }

func (h headerRT) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set(h.k, h.v)
	return transport.RoundTrip(r)
}

func TestTokenHeaderOnly(t *testing.T) {
	c := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.String(), tok) {
			t.Errorf("token in URL %s", r.URL)
		}
		if strings.HasPrefix(r.URL.Path, "/Users/") {
			t.Errorf("requested %s", r.URL.Path)
		}
		if r.URL.Path == "/System/Info/Public" {
			fmt.Fprint(w, `{"Id":"a","Version":"1","ProductName":"Jellyfin Server"}`)
			return
		}
		if r.Header.Get("Authorization") != `MediaBrowser Token="`+tok+`"` {
			t.Errorf("auth %q", r.Header.Get("Authorization"))
		}
		if strings.HasSuffix(r.URL.Path, "/Latest") {
			fmt.Fprint(w, `[]`)
		} else if strings.HasSuffix(r.URL.Path, "/Primary") {
			w.Header().Set("Content-Type", "image/png")
		} else if r.URL.Path == "/Users" || r.URL.Path == "/Sessions" {
			fmt.Fprint(w, `[]`)
		} else {
			fmt.Fprint(w, `{"Items":[]}`)
		}
	})
	ctx := context.Background()
	c.Check(ctx)
	c.Users(ctx)
	c.Sessions(ctx)
	c.History(ctx, "u1", 5, time.Time{}, time.Time{})
	c.Recent(ctx, "u1", 5, time.Time{}, time.Time{})
	now := time.Now()
	c.History(ctx, "u1", 5, now.Add(-time.Hour), now)
	c.Recent(ctx, "u1", 5, now.Add(-time.Hour), now)
	c.Photo(ctx, "abc", 100)
}

func TestRedact(t *testing.T) {
	for _, s := range []string{
		`Authorization: MediaBrowser Token="abcdef123456", Client="x"`,
		`GET /x?api_key=abcdef123456&y=1 failed`,
	} {
		out := Redact(s)
		if strings.Contains(out, "abcdef123456") || !strings.Contains(out, "[redacted]") {
			t.Errorf("%q -> %q", s, out)
		}
	}
	if got := Redact("plain message"); got != "plain message" {
		t.Errorf("%q", got)
	}
}

func TestCrossHostRedirectNotFollowed(t *testing.T) {
	hit := false
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit = true
		if r.Header.Get("Authorization") != "" {
			t.Error("token forwarded to another host")
		}
	}))
	defer other.Close()
	c := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, strings.Replace(other.URL, "127.0.0.1", "localhost", 1)+"/x", http.StatusFound)
	})
	_, err := c.Sessions(context.Background())
	if err == nil || hit {
		t.Fatalf("err %v hit %v", err, hit)
	}
	if strings.Contains(err.Error(), "http://") {
		t.Errorf("URL leaked in error: %v", err)
	}
}

func TestPoster(t *testing.T) {
	for _, c := range []struct {
		name string
		it   Item
		want string
	}{
		{"episode with series image", Item{ID: "e", Type: "Episode", SeriesID: "s", SeriesPrimaryImageTag: "t"}, "s"},
		{"episode without series image", Item{ID: "e", Type: "Episode", SeriesID: "s"}, "e"},
		{"season with series image", Item{ID: "se", Type: "Season", SeriesID: "s", SeriesPrimaryImageTag: "t"}, "s"},
		{"movie", Item{ID: "m", Type: "Movie", SeriesID: "x", SeriesPrimaryImageTag: "t"}, "m"},
		{"track with album image", Item{ID: "a", Type: "Audio", AlbumID: "al", AlbumPrimaryImageTag: "t"}, "al"},
		{"track without album image", Item{ID: "a", Type: "Audio", AlbumID: "al"}, "a"},
	} {
		if got := c.it.Poster(); got != c.want {
			t.Errorf("%s: %q want %q", c.name, got, c.want)
		}
	}
}

// Grouped additions are often a series or season first added long ago:
// its newest addition (DateLastMediaAdded) is when it was added, as far as
// the list of additions goes.
func TestRecentGroupedUsesLastMediaAdded(t *testing.T) {
	c := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if f := r.URL.Query().Get("fields"); f != "DateCreated,DateLastMediaAdded" {
			t.Errorf("fields %q", f)
		}
		fmt.Fprint(w, `[
 {"Id":"sh1","Type":"Series","Name":"Show","ChildCount":3,"DateCreated":"2023-01-01T00:00:00Z","DateLastMediaAdded":"2026-12-18T09:00:00.1234567Z"},
 {"Id":"se1","Type":"Season","Name":"Season 2","DateCreated":"2024-01-01T00:00:00Z","DateLastMediaAdded":"2026-12-17T09:00:00Z"},
 {"Id":"sh2","Type":"Series","Name":"Old","DateCreated":"2025-05-01T00:00:00Z"},
 {"Id":"m1","Type":"Movie","Name":"Film","DateCreated":"2026-12-16T09:00:00Z","DateLastMediaAdded":"2026-12-19T09:00:00Z"}]`)
	})
	got, _, err := c.Recent(context.Background(), "u1", 8, time.Time{}, time.Time{})
	if err != nil || len(got) != 4 {
		t.Fatalf("%v %+v", err, got)
	}
	for i, want := range []time.Time{
		time.Date(2026, 12, 18, 9, 0, 0, 123456700, time.UTC),
		time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC),
		time.Date(2025, 5, 1, 0, 0, 0, 0, time.UTC),   // no DateLastMediaAdded: DateCreated
		time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC), // a movie keeps DateCreated
	} {
		if !got[i].AddedAt.Equal(want) {
			t.Errorf("%s added %v, want %v", got[i].ID, got[i].AddedAt, want)
		}
	}
	if got[0].ChildCount != 3 {
		t.Errorf("child count %d", got[0].ChildCount)
	}
}

// Without a window, history asks for only the n plays it needs; with one,
// it pages at full size.
func TestHistoryPageSize(t *testing.T) {
	var limits []string
	c := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		limits = append(limits, r.URL.Query().Get("limit"))
		fmt.Fprint(w, `{"Items":[]}`)
	})
	ctx := context.Background()
	c.History(ctx, "u1", 8, time.Time{}, time.Time{})
	c.History(ctx, "u1", 500, time.Time{}, time.Time{})
	c.History(ctx, "u1", 8, time.Now().Add(-time.Hour), time.Time{})
	if want := []string{"8", "100", "100"}; fmt.Sprint(limits) != fmt.Sprint(want) {
		t.Fatalf("limits %v, want %v", limits, want)
	}
}

// Plays without a usable date are left out (they would show as 1970); a
// date without an offset is UTC.
func TestHistoryPlayDates(t *testing.T) {
	c := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"Items":[
 {"Id":"a","Type":"Movie","Name":"A","UserData":{"LastPlayedDate":"2026-12-18T20:00:00.1234567"}},
 {"Id":"b","Type":"Movie","Name":"B","UserData":{}},
 {"Id":"c","Type":"Movie","Name":"C","UserData":{"LastPlayedDate":"yesterday"}},
 {"Id":"d","Type":"Movie","Name":"D"},
 {"Id":"e","Type":"Movie","Name":"E","UserData":{"LastPlayedDate":"2026-12-17T20:00:00Z"}}]}`)
	})
	for _, win := range [][2]time.Time{{}, {time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), {}}} {
		got, _, err := c.History(context.Background(), "u1", 10, win[0], win[1])
		if err != nil || len(got) != 2 || got[0].ID != "a" || got[1].ID != "e" {
			t.Fatalf("window %v: %v %+v", win, err, got)
		}
		if want := time.Date(2026, 12, 18, 20, 0, 0, 123456700, time.UTC); !got[0].PlayedAt.Equal(want) {
			t.Fatalf("no-offset date %v, want %v", got[0].PlayedAt, want)
		}
	}
}

// Emby answers the same API: Check refuses any server that does not call
// itself Jellyfin, before the token is sent.
func TestCheckRejectsEmby(t *testing.T) {
	tokenSent := false
	c := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			tokenSent = true
		}
		switch r.URL.Path {
		case "/System/Info/Public":
			fmt.Fprint(w, `{"Id":"abc","Version":"4.8.10.0","ProductName":"Emby Server"}`)
		case "/System/Info":
			fmt.Fprint(w, `{"Version":"4.8.10.0"}`)
		}
	})
	if _, err := c.Check(context.Background()); !errors.Is(err, ErrNotJellyfin) {
		t.Fatalf("check of Emby: %v, want ErrNotJellyfin", err)
	}
	if tokenSent {
		t.Fatal("token sent to a server that is not Jellyfin")
	}
}
