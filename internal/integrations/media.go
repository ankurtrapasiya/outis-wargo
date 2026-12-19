// SPDX-License-Identifier: AGPL-3.0-only

package integrations

import (
	"cmp"
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kushalpandya/wargo/internal/httpx"
)

// The media API merges what every configured media server (Plex and
// Jellyfin) reports into one view. Keys are namespaced
// "<provider>:<native key>" by each provider so they never collide across
// servers.

const (
	mediaActivityTTL = 10 * time.Second
	mediaUsersTTL    = 10 * time.Minute
	// mediaFetchTimeout bounds a fetch of the page's activity or of the
	// streams.
	mediaFetchTimeout = 10 * time.Second
	// mediaPageN is how many plays and additions the page shows, and
	// mediaMaxN the most a caller may ask for.
	mediaPageN = 8
	mediaMaxN  = 50
)

var errMediaNotConfigured = httpx.Errorf(http.StatusConflict, "not_configured", "No media server is configured")

// MediaSession is an active stream.
type MediaSession struct {
	Provider   string `json:"provider"`
	SessionKey string `json:"sessionKey,omitempty"`
	ItemKey    string `json:"itemKey,omitempty"`
	// ShowKey is the show's item key for an episode.
	ShowKey          string `json:"showKey,omitempty"`
	Type             string `json:"type"`
	Title            string `json:"title"`
	ParentTitle      string `json:"parentTitle,omitempty"`
	GrandparentTitle string `json:"grandparentTitle,omitempty"`
	ParentIndex      int64  `json:"parentIndex"`
	Index            int64  `json:"index"`
	Year             int64  `json:"year,omitempty"`
	ViewOffset       int64  `json:"viewOffset"`
	Duration         int64  `json:"duration"`
	User             string `json:"user,omitempty"`
	Player           string `json:"player,omitempty"`
	Product          string `json:"product,omitempty"`
	// State is playing, paused or buffering.
	State string `json:"state"`
	Local bool   `json:"local"`
	// Decision is transcode, directstream or directplay.
	Decision string `json:"decision"`
	Thumb    string `json:"thumb,omitempty"`
}

// MediaItem is a history entry or a recently added item.
type MediaItem struct {
	Provider         string `json:"provider"`
	Key              string `json:"key"`
	Type             string `json:"type"`
	Title            string `json:"title"`
	ParentTitle      string `json:"parentTitle,omitempty"`
	GrandparentTitle string `json:"grandparentTitle,omitempty"`
	ParentIndex      int64  `json:"parentIndex"`
	Index            int64  `json:"index"`
	Year             int64  `json:"year,omitempty"`
	LeafCount        int64  `json:"leafCount,omitempty"`
	// At is when it was watched (history) or added (recent), unix seconds.
	At    int64  `json:"at"`
	User  string `json:"user,omitempty"`
	Thumb string `json:"thumb,omitempty"`
}

// MediaActivity is returned by GET /api/media/activity. A failing section
// of a provider is missing from the lists with its message in Errors, keyed
// "<provider>.<section>" (sections: sessions, history, recent). Notes, keyed
// the same way, say what a section that loaded leaves out; they are not
// failures.
type MediaActivity struct {
	Sessions []MediaSession    `json:"sessions"`
	History  []MediaItem       `json:"history"`
	Recent   []MediaItem       `json:"recent"`
	Errors   map[string]string `json:"errors,omitempty"`
	Notes    map[string]string `json:"notes,omitempty"`
	// WebURLs links each provider to its web app (none for loopback).
	WebURLs   map[string]string `json:"webUrls,omitempty"`
	UpdatedAt time.Time         `json:"updatedAt"`
	// RecentTruncated names the providers whose search for additions in a
	// date range stopped at its page limit: older ones may be missing.
	RecentTruncated map[string]bool `json:"recentTruncated,omitempty"`
}

// mediaWindow asks for n plays and additions between from and to (a zero
// time is no bound). sessionsOnly asks for the active streams alone (the
// stream watcher): history and additions are not fetched, and a failed
// sessions request fails the fetch.
type mediaWindow struct {
	n            int
	from, to     time.Time
	sessionsOnly bool
}

// providerActivity is one provider's activity. Errors maps a failed section
// (sessions, history, recent) to its message, Notes a section that loaded
// with something left out.
type providerActivity struct {
	Sessions        []MediaSession
	History, Recent []MediaItem
	Errors, Notes   map[string]string
	// Truncated: the search for additions in a range hit its page limit.
	Truncated bool
	WebURL    string
}

// mediaProvider is a media server the media API reads from.
type mediaProvider interface {
	// ID is the provider's name in keys, errors and query parameters.
	ID() string
	// Name is the display name.
	Name() string
	// Configured is false while switched off or incomplete.
	Configured() bool
	// CacheKey changes whenever cached activity no longer applies.
	CacheKey() string
	// Available reports whether the configured server answers its health
	// check (cached, like the settings status).
	Available(ctx context.Context) bool
	// ErrString words a failure of this provider for MediaActivity.Errors.
	ErrString(err error) string
	// Fetch reads activity; it errors only when every section failed.
	Fetch(ctx context.Context, win mediaWindow) (*providerActivity, error)
	// Photo fetches a poster at path (ValidThumb) about width pixels wide.
	Photo(ctx context.Context, path string, width int) (body []byte, contentType string, err error)
	ValidThumb(path string) bool
}

// mediaProviders lists every media provider, configured or not, in display
// order: Plex first.
func (s *Service) mediaProviders() []mediaProvider {
	if s.testProviders != nil {
		return s.testProviders
	}
	return []mediaProvider{s.plexProv, s.jellyfinProv}
}

// mediaProvider finds a provider by id; nil when unknown.
func (s *Service) mediaProvider(id string) mediaProvider {
	for _, p := range s.mediaProviders() {
		if p.ID() == id {
			return p
		}
	}
	return nil
}

// serverProvider implements the mediaProvider methods that come from the
// server's integration settings.
type serverProvider struct {
	s  *Service
	ms *mediaServer
}

func (p serverProvider) ID() string       { return p.ms.id }
func (p serverProvider) Name() string     { return p.ms.name }
func (p serverProvider) Configured() bool { return p.s.effectiveMedia(p.ms).configured() }
func (p serverProvider) CacheKey() string { return p.s.effectiveMedia(p.ms).key() }

func (p serverProvider) Available(ctx context.Context) bool {
	return p.s.mediaStatus(ctx, p.ms, false).Available
}

func (p serverProvider) ErrString(err error) string { return p.ms.errString(err) }

// webURL links to the server's web app (/web/index.html for Plex and
// Jellyfin), except for loopback addresses, which would point at the
// visitor's own machine.
func webURL(base string) string {
	u, err := url.Parse(base)
	if err != nil {
		return ""
	}
	h := u.Hostname()
	if strings.EqualFold(h, "localhost") {
		return ""
	}
	if ip := net.ParseIP(h); ip != nil && ip.IsLoopback() {
		return ""
	}
	return strings.TrimRight(base, "/") + "/web/index.html"
}

func notConfigured(p mediaProvider) error {
	return httpx.Errorf(http.StatusConflict, "not_configured", p.Name()+" is not configured")
}

// mediaErrString is a failure of provider p as shown in
// MediaActivity.Errors.
func mediaErrString(p mediaProvider, err error) string {
	var he *httpx.Error
	switch {
	case errors.As(err, &he):
		return he.Message
	case errors.Is(err, context.DeadlineExceeded):
		return "The service did not respond in time"
	}
	return p.ErrString(err)
}

// --- cache ---

// mediaCache keeps each provider's last result, failures included, for
// mediaActivityTTL, and runs one fetch per provider at a time.
type mediaCache struct {
	mu      sync.Mutex
	entries map[string]*mediaCacheEntry
}

type mediaCacheEntry struct {
	key    string
	at     time.Time
	data   *providerActivity
	err    error
	flight *mediaFetch
}

// mediaFetch is a fetch in progress; done closes when at/data/err are set.
type mediaFetch struct {
	key  string
	done chan struct{}
	at   time.Time
	data *providerActivity
	err  error
}

// cachedActivity returns p's cached page activity or waits for the one
// fetch in progress, starting it if needed. The fetch is detached from the
// caller, so a closed tab neither cancels it nor caches its cancellation.
func (s *Service) cachedActivity(ctx context.Context, p mediaProvider) (*providerActivity, time.Time, error) {
	key := p.CacheKey()
	c := &s.mediaAct
	c.mu.Lock()
	if c.entries == nil {
		c.entries = map[string]*mediaCacheEntry{}
	}
	e := c.entries[p.ID()]
	if e == nil {
		e = &mediaCacheEntry{}
		c.entries[p.ID()] = e
	}
	if e.key == key && s.now().Sub(e.at) < mediaActivityTTL {
		defer c.mu.Unlock()
		return e.data, e.at, e.err
	}
	f := e.flight
	if f == nil || f.key != key {
		f = &mediaFetch{key: key, done: make(chan struct{})}
		e.flight = f
		go s.fetchActivity(context.WithoutCancel(ctx), p, e, f)
	}
	c.mu.Unlock()
	select {
	case <-f.done:
		return f.data, f.at, f.err
	case <-ctx.Done():
		return nil, time.Time{}, ctx.Err()
	}
}

func (s *Service) fetchActivity(ctx context.Context, p mediaProvider, e *mediaCacheEntry, f *mediaFetch) {
	ctx, cancel := context.WithTimeout(ctx, mediaFetchTimeout)
	defer cancel()
	data, err := p.Fetch(ctx, mediaWindow{n: mediaPageN})
	c := &s.mediaAct
	c.mu.Lock()
	f.at, f.data, f.err = s.now(), data, err
	e.key, e.at, e.data, e.err = f.key, f.at, data, err
	if e.flight == f {
		e.flight = nil
	}
	c.mu.Unlock()
	close(f.done)
}

// --- activity ---

// mediaActivity returns the merged activity of every configured provider,
// or of providerID alone. A nil win is the page's cached view; otherwise
// the window is fetched afresh. With several providers, one failing adds
// its errors; only all failing fails the call.
func (s *Service) mediaActivity(ctx context.Context, providerID string, win *mediaWindow) (*MediaActivity, error) {
	var ps []mediaProvider
	if providerID != "" {
		p := s.mediaProvider(providerID)
		if p == nil {
			return nil, httpx.BadRequest("unknown provider " + strconv.Quote(providerID))
		}
		if !p.Configured() {
			return nil, notConfigured(p)
		}
		ps = []mediaProvider{p}
	} else {
		for _, p := range s.mediaProviders() {
			if p.Configured() {
				ps = append(ps, p)
			}
		}
		if len(ps) == 0 {
			return nil, errMediaNotConfigured
		}
	}

	type result struct {
		data *providerActivity
		at   time.Time
		err  error
	}
	res := make([]result, len(ps))
	var wg sync.WaitGroup
	if win == nil {
		for i, p := range ps {
			wg.Go(func() { res[i].data, res[i].at, res[i].err = s.cachedActivity(ctx, p) })
		}
	} else {
		fctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		for i, p := range ps {
			wg.Go(func() {
				res[i].data, res[i].err = p.Fetch(fctx, *win)
				res[i].at = s.now()
			})
		}
	}
	wg.Wait()

	n := mediaPageN
	if win != nil {
		n = win.n
	}
	out := &MediaActivity{Sessions: []MediaSession{}, History: []MediaItem{}, Recent: []MediaItem{}}
	errs, notes, webs, trunc := map[string]string{}, map[string]string{}, map[string]string{}, map[string]bool{}
	var firstErr error
	ok := 0
	for i, p := range ps {
		r, id := res[i], p.ID()
		if r.err != nil {
			if firstErr == nil {
				firstErr = r.err
			}
			msg := mediaErrString(p, r.err)
			for _, sec := range []string{"sessions", "history", "recent"} {
				errs[id+"."+sec] = msg
			}
			continue
		}
		ok++
		if out.UpdatedAt.IsZero() || r.at.Before(out.UpdatedAt) {
			out.UpdatedAt = r.at
		}
		d := r.data
		out.Sessions = append(out.Sessions, d.Sessions...)
		out.History = append(out.History, d.History...)
		out.Recent = append(out.Recent, d.Recent...)
		for sec, msg := range d.Errors {
			errs[id+"."+sec] = msg
		}
		for sec, msg := range d.Notes {
			notes[id+"."+sec] = msg
		}
		if d.WebURL != "" {
			webs[id] = d.WebURL
		}
		if d.Truncated {
			trunc[id] = true
		}
	}
	if ok == 0 {
		return nil, firstErr
	}
	// playing before paused or buffering
	sort.SliceStable(out.Sessions, func(i, j int) bool {
		return out.Sessions[i].State == "playing" && out.Sessions[j].State != "playing"
	})
	newest := func(a, b MediaItem) int { return cmp.Compare(b.At, a.At) }
	slices.SortStableFunc(out.History, newest)
	slices.SortStableFunc(out.Recent, newest)
	out.History = out.History[:min(len(out.History), n)]
	out.Recent = out.Recent[:min(len(out.Recent), n)]
	if len(errs) > 0 {
		out.Errors = errs
	}
	if len(notes) > 0 {
		out.Notes = notes
	}
	if len(webs) > 0 {
		out.WebURLs = webs
	}
	if len(trunc) > 0 {
		out.RecentTruncated = trunc
	}
	return out, nil
}

// handleMediaActivity serves the page's activity or, given any of limit (1
// to mediaMaxN), from and to (RFC 3339), the plays and additions in that
// window, fetched afresh. provider asks one server only.
func (s *Service) handleMediaActivity(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	var win *mediaWindow
	if q.Has("limit") || q.Has("from") || q.Has("to") {
		v, err := parseMediaWindow(q)
		if err != nil {
			return err
		}
		win = &v
	}
	act, err := s.mediaActivity(r.Context(), q.Get("provider"), win)
	if err != nil {
		return upstream(err)
	}
	httpx.OK(w, act)
	return nil
}

func parseMediaWindow(q url.Values) (mediaWindow, error) {
	win := mediaWindow{n: mediaPageN}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > mediaMaxN {
			return win, httpx.BadRequest("limit must be 1 to " + strconv.Itoa(mediaMaxN))
		}
		win.n = n
	}
	for key, t := range map[string]*time.Time{"from": &win.from, "to": &win.to} {
		if v := q.Get(key); v != "" {
			p, err := time.Parse(time.RFC3339, v)
			if err != nil {
				return win, httpx.BadRequest(key + " must be an RFC 3339 time")
			}
			*t = p
		}
	}
	if !win.from.IsZero() && !win.to.IsZero() && win.from.After(win.to) {
		return win, httpx.BadRequest("from must not be after to")
	}
	return win, nil
}

// --- posters ---

// thumbWidths are the poster widths served (the next one up is used).
var thumbWidths = []int{80, 120, 160, 240}

// handleMediaThumb proxies a small poster so the browser never needs the
// server's secret. Only paths the provider allows are fetched.
func (s *Service) handleMediaThumb(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	p := s.mediaProvider(q.Get("provider"))
	if p == nil {
		return httpx.BadRequest("unknown provider")
	}
	if !p.Configured() {
		return notConfigured(p)
	}
	path := q.Get("path")
	if !p.ValidThumb(path) {
		return httpx.BadRequest("invalid image path")
	}
	width := 120
	if v := q.Get("w"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return httpx.BadRequest("invalid width")
		}
		width = n
	}
	// A few sizes only, so the server and the browser cache can reuse them.
	width = thumbWidths[min(sort.SearchInts(thumbWidths, width), len(thumbWidths)-1)]
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	b, ct, err := p.Photo(ctx, path, width)
	if err != nil {
		return upstream(err)
	}
	h := w.Header()
	h.Set("Content-Type", ct)
	h.Set("Content-Length", strconv.Itoa(len(b)))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cache-Control", "private, max-age=86400")
	_, err = w.Write(b)
	return err
}

// --- feature ---

// MediaFeature exposes /api/media/*.
type MediaFeature struct{ *Service }

func (s *Service) Media() *MediaFeature { return &MediaFeature{s} }

// Capabilities reports media as available when any provider answers, with
// the available providers' ids (providers) and the configured ones'
// (configured, answering or not), both in display order.
func (f *MediaFeature) Capabilities(ctx context.Context) (string, any) {
	providers, configured := []string{}, []string{}
	for _, p := range f.mediaProviders() {
		if !p.Configured() {
			continue
		}
		configured = append(configured, p.ID())
		if p.Available(ctx) {
			providers = append(providers, p.ID())
		}
	}
	return "media", map[string]any{"available": len(providers) > 0, "providers": providers, "configured": configured}
}

func (f *MediaFeature) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/media/activity", httpx.Handler(f.handleMediaActivity))
	mux.HandleFunc("GET /api/media/thumb", httpx.Handler(f.handleMediaThumb))
}
