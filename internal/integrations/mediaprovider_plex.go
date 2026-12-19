// SPDX-License-Identifier: AGPL-3.0-only

package integrations

import (
	"context"
	"regexp"
	"strconv"
	"sync"
	"time"

	"github.com/kushalpandya/wargo/internal/integrations/plex"
)

// plexProvider is Plex behind the media API.
type plexProvider struct {
	serverProvider

	// account names by id, for the server accKey, fetched at accAt.
	mu     sync.Mutex
	acc    map[int64]string
	accAt  time.Time
	accKey string
}

var plexThumbRe = regexp.MustCompile(`^/library/metadata/\d{1,12}/thumb(/\d{1,20})?$`)

func (p *plexProvider) ValidThumb(path string) bool { return plexThumbRe.MatchString(path) }

func safeThumb(p string) string {
	if plexThumbRe.MatchString(p) {
		return p
	}
	return ""
}

func (p *plexProvider) Photo(ctx context.Context, path string, width int) ([]byte, string, error) {
	c, err := p.s.plexClient(p.s.effectiveMedia(p.ms))
	if err != nil {
		return nil, "", err
	}
	return c.Photo(ctx, path, width, width*3/2)
}

// accounts are the cached account names of server key and whether they
// need fetching again.
func (p *plexProvider) accounts(key string, now time.Time) (map[int64]string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.accKey != key {
		return nil, true // another server: its account names don't apply
	}
	return p.acc, p.acc == nil || now.Sub(p.accAt) > mediaUsersTTL
}

// storeAccounts keeps acc as server key's account names (nil, a failed
// fetch, keeps what was there).
func (p *plexProvider) storeAccounts(key string, acc map[int64]string, now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if acc != nil {
		p.acc, p.accAt, p.accKey = acc, now, key
	}
}

// plexKey namespaces a Plex key; an empty key stays empty.
func plexKey(k string) string {
	if k == "" {
		return ""
	}
	return "plex:" + k
}

// Fetch reads sessions, history and additions, reusing the cached account
// names while they are fresh; sessionsOnly reads the sessions alone.
func (p *plexProvider) Fetch(ctx context.Context, win mediaWindow) (*providerActivity, error) {
	s := p.s
	st := s.effectiveMedia(p.ms)
	c, err := s.plexClient(st)
	if err != nil {
		return nil, err
	}
	if win.sessionsOnly {
		ss, err := c.Sessions(ctx)
		if err != nil {
			return nil, err
		}
		return &providerActivity{Sessions: plexSessions(ss), WebURL: webURL(st.URL)}, nil
	}
	key := st.key()
	acc, needAcc := p.accounts(key, s.now())

	var (
		wg                 sync.WaitGroup
		ss, hs, rs         []plex.Metadata
		ssErr, hsErr, rErr error
		truncated          bool
	)
	wg.Go(func() { ss, ssErr = c.Sessions(ctx) })
	wg.Go(func() { hs, hsErr = c.History(ctx, win.n, win.from, win.to) })
	wg.Go(func() { rs, truncated, rErr = c.RecentlyAdded(ctx, win.n, win.from, win.to) })
	if needAcc {
		wg.Go(func() {
			if m, err := c.Accounts(ctx); err == nil {
				acc = m
			}
		})
	}
	wg.Wait()
	if needAcc {
		p.storeAccounts(key, acc, s.now())
	}
	if ssErr != nil && hsErr != nil && rErr != nil {
		return nil, ssErr
	}

	out := &providerActivity{WebURL: webURL(st.URL), Truncated: truncated}
	errs := map[string]string{}
	if ssErr != nil {
		errs["sessions"] = plexErrString(ssErr)
	}
	if hsErr != nil {
		errs["history"] = plexErrString(hsErr)
	}
	if rErr != nil {
		errs["recent"] = plexErrString(rErr)
	}
	if len(errs) > 0 {
		out.Errors = errs
	}
	out.Sessions = plexSessions(ss)
	item := func(m plex.Metadata, at int64, key string) MediaItem {
		return MediaItem{
			Provider: "plex",
			Key:      plexKey(key), Type: m.Type, Title: m.Title, ParentTitle: m.ParentTitle, GrandparentTitle: m.GrandparentTitle,
			ParentIndex: int64(m.ParentIndex), Index: int64(m.Index), Year: int64(m.Year), LeafCount: int64(m.LeafCount),
			At: at, Thumb: safeThumb(m.Poster()),
		}
	}
	for i, m := range hs {
		k := m.HistoryKey
		if k == "" {
			k = "h" + strconv.Itoa(i)
		}
		v := item(m, int64(m.ViewedAt), k)
		v.User = acc[int64(m.AccountID)]
		out.History = append(out.History, v)
	}
	for i, m := range rs {
		k := m.RatingKey
		if k == "" {
			k = "r" + strconv.Itoa(i)
		}
		out.Recent = append(out.Recent, item(m, int64(m.AddedAt), k))
	}
	return out, nil
}

// plexSessions are Plex's active streams in the media API's shape.
func plexSessions(ss []plex.Metadata) []MediaSession {
	out := make([]MediaSession, 0, len(ss))
	for _, m := range ss {
		v := MediaSession{
			Provider:   "plex",
			SessionKey: plexKey(m.SessionKey), ItemKey: plexKey(m.RatingKey), ShowKey: plexKey(m.GrandparentRatingKey),
			Type: m.Type, Title: m.Title, ParentTitle: m.ParentTitle, GrandparentTitle: m.GrandparentTitle,
			ParentIndex: int64(m.ParentIndex), Index: int64(m.Index), Year: int64(m.Year),
			ViewOffset: int64(m.ViewOffset), Duration: int64(m.Duration),
			Decision: m.Decision(), Thumb: safeThumb(m.Poster()), State: "playing",
		}
		if m.User != nil {
			v.User = m.User.Title
		}
		if m.Player != nil {
			v.Player, v.Product, v.Local = m.Player.Title, m.Player.Product, bool(m.Player.Local)
			if m.Player.State != "" {
				v.State = m.Player.State
			}
		}
		out = append(out, v)
	}
	return out
}
