// SPDX-License-Identifier: AGPL-3.0-only

package integrations

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/kushalpandya/wargo/internal/notify"
)

// streamCarry is how long a failing provider's last good streams are still
// reported. notify.Center ends every stream missing from a report, so
// without the carry a short outage of one server would end its streams and
// push them again once it answers.
const streamCarry = 2 * time.Minute

// providerStreams is one provider's streams for a watch cycle. Configured
// is false when it is switched off or incomplete (it then contributes
// nothing); Err is set when its sessions did not load.
type providerStreams struct {
	ID         string
	Configured bool
	List       []notify.Stream
	Err        error
}

// streamMerger turns each cycle's per-provider results into the one list
// notify.Center takes, carrying a failing provider's last good list for up
// to streamCarry. Used by one goroutine only; the zero value is a fresh
// start.
type streamMerger struct {
	last map[string]lastStreams
	// loaded holds the providers that have had a good list since they were
	// switched on (or since the merger started).
	loaded map[string]bool
}

type lastStreams struct {
	list []notify.Stream
	at   time.Time
}

// merge returns every configured provider's streams, in results order: a
// fresh list where it loaded, the last good one (no older than streamCarry)
// where it failed. A provider not configured, or not in results, is
// forgotten at once. first names the providers whose list is their first
// good one, so a baseline for their streams.
func (m *streamMerger) merge(now time.Time, results []providerStreams) (list []notify.Stream, first []string) {
	next := make(map[string]lastStreams, len(results))
	loaded := make(map[string]bool, len(results))
	list = []notify.Stream{}
	for _, r := range results {
		if !r.Configured {
			continue
		}
		if r.Err == nil && !m.loaded[r.ID] {
			first = append(first, r.ID)
		}
		loaded[r.ID] = m.loaded[r.ID] || r.Err == nil
		l, ok := m.last[r.ID]
		if r.Err == nil {
			l, ok = lastStreams{list: r.List, at: now}, true
		} else if ok && now.Sub(l.at) > streamCarry {
			ok = false
		}
		if ok {
			next[r.ID] = l
			list = append(list, l.list...)
		}
	}
	m.last, m.loaded = next, loaded
	return list, first
}

// reportable is true when some provider loaded, or one that had streams
// was switched off (they end at once); otherwise a report would end every
// carried stream for nothing.
func (m *streamMerger) reportable(results []providerStreams) bool {
	for _, r := range results {
		if _, had := m.last[r.ID]; (r.Configured && r.Err == nil) || (!r.Configured && had) {
			return true
		}
	}
	return false
}

// streamsConfigured reports whether any media server is set up.
func (s *Service) streamsConfigured() bool {
	for _, p := range s.mediaProviders() {
		if p.Configured() {
			return true
		}
	}
	return false
}

// fetchStreams reads every provider's sessions, each on its own so that one
// failing does not fail the others. A provider switched off during its
// fetch is reported as not configured.
func (s *Service) fetchStreams(ctx context.Context) []providerStreams {
	ps := s.mediaProviders()
	out := make([]providerStreams, len(ps))
	var wg sync.WaitGroup
	for i, p := range ps {
		out[i].ID = p.ID()
		if !p.Configured() {
			continue
		}
		wg.Go(func() {
			list, err := sessionStreams(ctx, p)
			if p.Configured() {
				out[i].Configured, out[i].List, out[i].Err = true, list, err
			}
		})
	}
	wg.Wait()
	return out
}

// sessionStreams reads p's sessions alone, never through the page's cache
// (which a sessions-only result must not fill).
func sessionStreams(ctx context.Context, p mediaProvider) ([]notify.Stream, error) {
	ctx, cancel := context.WithTimeout(ctx, mediaFetchTimeout)
	defer cancel()
	a, err := p.Fetch(ctx, mediaWindow{sessionsOnly: true})
	if err != nil {
		return nil, err
	}
	if msg := a.Errors["sessions"]; msg != "" {
		return nil, errors.New(msg)
	}
	return toStreams(a.Sessions), nil
}
