// SPDX-License-Identifier: AGPL-3.0-only

package integrations

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kushalpandya/wargo/internal/config"
)

// fakeProvider is a mediaProvider with scripted results.
type fakeProvider struct {
	id, name   string
	configured bool
	down       bool
	act        *providerActivity
	err        error
	// gate, when set, holds Fetch until it is closed.
	gate    chan struct{}
	fetches atomic.Int32

	mu        sync.Mutex
	lastWin   mediaWindow
	photoPath string
	photoW    int
	photos    int
}

func (f *fakeProvider) ID() string       { return f.id }
func (f *fakeProvider) Name() string     { return f.name }
func (f *fakeProvider) Configured() bool { return f.configured }
func (f *fakeProvider) CacheKey() string { return f.id + "-key" }

// Available: a configured fake answers unless down is set.
func (f *fakeProvider) Available(context.Context) bool { return f.configured && !f.down }
func (f *fakeProvider) ErrString(err error) string     { return f.name + ": " + err.Error() }

func (f *fakeProvider) Fetch(ctx context.Context, win mediaWindow) (*providerActivity, error) {
	f.fetches.Add(1)
	if f.gate != nil {
		select {
		case <-f.gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	f.mu.Lock()
	f.lastWin = win
	f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	return f.act, nil
}

func (f *fakeProvider) Photo(_ context.Context, path string, width int) ([]byte, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.photoPath, f.photoW = path, width
	f.photos++
	return []byte("\x89PNGimg"), "image/png", nil
}

func (f *fakeProvider) ValidThumb(path string) bool { return strings.HasPrefix(path, "/ok/") }

func (f *fakeProvider) win() mediaWindow {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastWin
}

// twoProviders returns providers a and b with distinct, interleaving data.
func twoProviders() (*fakeProvider, *fakeProvider) {
	a := &fakeProvider{id: "a", name: "Alpha", configured: true, act: &providerActivity{
		Sessions: []MediaSession{
			{Provider: "a", SessionKey: "a:1", Title: "A paused", State: "paused"},
			{Provider: "a", SessionKey: "a:2", Title: "A playing", State: "playing"},
		},
		History: []MediaItem{{Provider: "a", Key: "a:h1", Title: "A100", At: 100}, {Provider: "a", Key: "a:h2", Title: "A80", At: 80}},
		Recent:  []MediaItem{{Provider: "a", Key: "a:r1", Title: "A50", At: 50}},
		Errors:  map[string]string{"history": "boom"},
		WebURL:  "http://a.example/web",
	}}
	b := &fakeProvider{id: "b", name: "Beta", configured: true, act: &providerActivity{
		Sessions: []MediaSession{{Provider: "b", SessionKey: "b:1", Title: "B playing", State: "playing"}},
		History: []MediaItem{{Provider: "b", Key: "b:h1", Title: "B90", At: 90}, {Provider: "b", Key: "b:h2", Title: "B70", At: 70},
			{Provider: "b", Key: "b:h3", Title: "B60", At: 60}},
		Recent:    []MediaItem{{Provider: "b", Key: "b:r1", Title: "B60", At: 60}, {Provider: "b", Key: "b:r2", Title: "B40", At: 40}},
		Truncated: true,
		Notes:     map[string]string{"history": "only some"},
		WebURL:    "http://b.example/web",
	}}
	return a, b
}

func mediaHarness(t *testing.T, ps ...mediaProvider) *harness {
	t.Helper()
	h := newHarness(t, config.Config{})
	h.s.testProviders = ps
	return h
}

func titles[T MediaSession | MediaItem](list []T) string {
	var out []string
	for _, v := range list {
		switch x := any(v).(type) {
		case MediaSession:
			out = append(out, x.Title)
		case MediaItem:
			out = append(out, x.Title)
		}
	}
	return strings.Join(out, ",")
}

func TestMergeActivityTwoProviders(t *testing.T) {
	a, b := twoProviders()
	h := mediaHarness(t, a, b)
	act, err := h.s.mediaActivity(t.Context(), "", &mediaWindow{n: 3})
	if err != nil {
		t.Fatal(err)
	}
	if got := titles(act.Sessions); got != "A playing,B playing,A paused" {
		t.Fatalf("sessions %s", got)
	}
	if got := titles(act.History); got != "A100,B90,A80" {
		t.Fatalf("history %s", got)
	}
	if got := titles(act.Recent); got != "B60,A50,B40" {
		t.Fatalf("recent %s", got)
	}
	if len(act.Errors) != 1 || act.Errors["a.history"] != "boom" {
		t.Fatalf("errors %v", act.Errors)
	}
	if act.WebURLs["a"] != "http://a.example/web" || act.WebURLs["b"] != "http://b.example/web" || len(act.WebURLs) != 2 {
		t.Fatalf("web urls %v", act.WebURLs)
	}
	if len(act.Notes) != 1 || act.Notes["b.history"] != "only some" {
		t.Fatalf("notes %v", act.Notes)
	}
	if !act.RecentTruncated["b"] || act.RecentTruncated["a"] {
		t.Fatalf("truncated %v", act.RecentTruncated)
	}
	if a.win().n != 3 || b.win().n != 3 {
		t.Fatalf("window not passed: %v %v", a.win(), b.win())
	}
	// The providers' own data is untouched by merging.
	if titles(a.act.Sessions) != "A paused,A playing" || len(b.act.History) != 3 {
		t.Fatal("merge changed provider data")
	}
}

func TestMediaActivityOneProviderFails(t *testing.T) {
	a, b := twoProviders()
	b.err = errors.New("connection refused")
	h := mediaHarness(t, a, b)
	w, out := h.do(t, "GET", "/api/media/activity", nil)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if ss := out["sessions"].([]any); len(ss) != 2 || ss[0].(map[string]any)["provider"] != "a" {
		t.Fatalf("sessions %v", ss)
	}
	errs := out["errors"].(map[string]any)
	for _, k := range []string{"b.sessions", "b.history", "b.recent", "a.history"} {
		if errs[k] == nil {
			t.Fatalf("missing %s in %v", k, errs)
		}
	}
	// The failing provider words its own error.
	if errs["b.sessions"] != "Beta: connection refused" {
		t.Fatalf("message %v", errs["b.sessions"])
	}
	if u := out["webUrls"].(map[string]any); u["a"] == nil || u["b"] != nil {
		t.Fatalf("web urls %v", u)
	}
}

func TestMediaActivityAllFail(t *testing.T) {
	a, b := twoProviders()
	a.err, b.err = errors.New("a down"), errors.New("b down")
	h := mediaHarness(t, a, b)
	if _, err := h.s.mediaActivity(t.Context(), "", nil); err == nil || err.Error() != "a down" {
		t.Fatalf("err %v", err)
	}
	w, out := h.do(t, "GET", "/api/media/activity", nil)
	if w.Code != 502 || out["code"] != "upstream" {
		t.Fatalf("%d %v", w.Code, out)
	}
	// none configured at all
	a.configured, b.configured = false, false
	if w, out := h.do(t, "GET", "/api/media/activity", nil); w.Code != 409 || out["code"] != "not_configured" {
		t.Fatalf("none configured: %d %v", w.Code, out)
	}
}

func TestMediaActivityProviderFilter(t *testing.T) {
	a, b := twoProviders()
	c := &fakeProvider{id: "c", name: "Gamma"}
	h := mediaHarness(t, a, b, c)
	w, out := h.do(t, "GET", "/api/media/activity?provider=a", nil)
	if w.Code != 200 || len(out["sessions"].([]any)) != 2 || b.fetches.Load() != 0 {
		t.Fatalf("filter: %d %v (b fetches %d)", w.Code, out, b.fetches.Load())
	}
	if u := out["webUrls"].(map[string]any); len(u) != 1 {
		t.Fatalf("web urls %v", u)
	}
	if w, _ := h.do(t, "GET", "/api/media/activity?provider=zzz", nil); w.Code != 400 {
		t.Fatalf("unknown provider: %d", w.Code)
	}
	if w, out := h.do(t, "GET", "/api/media/activity?provider=c", nil); w.Code != 409 || out["code"] != "not_configured" {
		t.Fatalf("unconfigured provider: %d %v", w.Code, out)
	}
	// A named provider failing is the request failing.
	b.err = errors.New("b down")
	if w, out := h.do(t, "GET", "/api/media/activity?provider=b&limit=5", nil); w.Code != 502 || out["code"] != "upstream" {
		t.Fatalf("named failing provider: %d %v", w.Code, out)
	}
	if b.win().n != 5 {
		t.Fatalf("window %v", b.win())
	}
	// Windowed requests are checked as before, with the filter.
	if w, _ := h.do(t, "GET", "/api/media/activity?provider=a&limit=0", nil); w.Code != 400 {
		t.Fatalf("bad limit: %d", w.Code)
	}
}

func TestMediaActivityCacheSingleFlight(t *testing.T) {
	a, b := twoProviders()
	a.gate, b.gate = make(chan struct{}), make(chan struct{})
	h := mediaHarness(t, a, b)
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i := range 2 {
		wg.Go(func() {
			w, _ := h.do(t, "GET", "/api/media/activity", nil)
			codes[i] = w.Code
		})
	}
	// Let both requests reach the fetch before releasing it.
	for a.fetches.Load() == 0 || b.fetches.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond)
	close(a.gate)
	close(b.gate)
	wg.Wait()
	if codes[0] != 200 || codes[1] != 200 {
		t.Fatalf("codes %v", codes)
	}
	if a.fetches.Load() != 1 || b.fetches.Load() != 1 {
		t.Fatalf("fetches a=%d b=%d, want 1 each", a.fetches.Load(), b.fetches.Load())
	}
	// Cached for mediaActivityTTL, then fetched again.
	h.do(t, "GET", "/api/media/activity", nil)
	if a.fetches.Load() != 1 {
		t.Fatalf("not cached: %d", a.fetches.Load())
	}
	start := time.Now()
	h.s.now = func() time.Time { return start.Add(mediaActivityTTL + time.Second) }
	h.do(t, "GET", "/api/media/activity", nil)
	if a.fetches.Load() != 2 || b.fetches.Load() != 2 {
		t.Fatalf("after TTL: a=%d b=%d", a.fetches.Load(), b.fetches.Load())
	}
	// The page view asks for the page's count.
	if a.win().n != mediaPageN || !a.win().from.IsZero() {
		t.Fatalf("page window %v", a.win())
	}
	// A failure is cached too, so a down server is not asked on every call.
	a.err = errors.New("down")
	h.s.now = func() time.Time { return start.Add(2*mediaActivityTTL + 2*time.Second) }
	h.do(t, "GET", "/api/media/activity", nil)
	h.do(t, "GET", "/api/media/activity", nil)
	if a.fetches.Load() != 3 {
		t.Fatalf("failure not cached: a=%d, want 3", a.fetches.Load())
	}
}

func TestMediaCapabilityFromProviders(t *testing.T) {
	a, b := twoProviders()
	c := &fakeProvider{id: "c", name: "Gamma"}
	b.down = true
	h := mediaHarness(t, a, b, c)
	if v := capability(t, h.s.Media()); v["available"] != true || !slices.Equal(v["providers"].([]string), []string{"a"}) {
		t.Fatalf("capability %v", v)
	}
	a.down = true
	if v := capability(t, h.s.Media()); v["available"] != false || len(v["providers"].([]string)) != 0 {
		t.Fatalf("capability all down %v", v)
	}
	// configured lists what is set up, in display order, whether it answers
	// or not (Home tags rows by server from it).
	if v := capability(t, h.s.Media()); !slices.Equal(v["configured"].([]string), []string{"a", "b"}) {
		t.Fatalf("configured %v", v)
	}
}

func TestMediaThumbRouting(t *testing.T) {
	a, _ := twoProviders()
	c := &fakeProvider{id: "c", name: "Gamma"}
	h := mediaHarness(t, a, c)
	for _, q := range []string{"provider=zzz&path=/ok/1", "path=/ok/1", "provider=a&path=/bad/1", "provider=a&path=/ok/1&w=x"} {
		if w, _ := h.do(t, "GET", "/api/media/thumb?"+q, nil); w.Code != 400 {
			t.Errorf("%s: %d", q, w.Code)
		}
	}
	if w, out := h.do(t, "GET", "/api/media/thumb?provider=c&path=/ok/1", nil); w.Code != 409 || out["code"] != "not_configured" {
		t.Fatalf("unconfigured: %d %v", w.Code, out)
	}
	if a.photos != 0 || c.photos != 0 {
		t.Fatal("refused request reached the provider")
	}
	w, _ := h.do(t, "GET", "/api/media/thumb?provider=a&path=/ok/1&w=9999", nil)
	hd := w.Header()
	if w.Code != 200 || hd.Get("Content-Type") != "image/png" || hd.Get("X-Content-Type-Options") != "nosniff" ||
		hd.Get("Content-Security-Policy") != "default-src 'none'; sandbox" || hd.Get("Cache-Control") != "private, max-age=86400" ||
		a.photoPath != "/ok/1" || a.photoW != 240 {
		t.Fatalf("thumb: %d %v %s %d", w.Code, hd, a.photoPath, a.photoW)
	}
	for in, want := range map[string]int{"1": 80, "100": 120, "121": 160, "200": 240, "": 120} {
		if w, _ := h.do(t, "GET", "/api/media/thumb?provider=a&path=/ok/2&w="+in, nil); w.Code != 200 || a.photoW != want {
			t.Fatalf("width %q: %d %d", in, w.Code, a.photoW)
		}
	}
}
