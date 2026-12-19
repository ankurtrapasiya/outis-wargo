// SPDX-License-Identifier: AGPL-3.0-only

package integrations

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/kushalpandya/wargo/internal/notify"
)

func st(provider, key string) notify.Stream {
	return notify.Stream{Provider: provider, SessionKey: provider + ":" + key, Title: provider + " " + key}
}

func sessionKeys(list []notify.Stream) string {
	var out []string
	for _, s := range list {
		out = append(out, s.SessionKey)
	}
	return strings.Join(out, ",")
}

var t0 = time.Date(2026, 12, 19, 20, 0, 0, 0, time.UTC)

func TestMergeCarriesFailedProvider(t *testing.T) {
	var m streamMerger
	m.merge(t0, []providerStreams{
		{ID: "a", Configured: true, List: []notify.Stream{st("a", "1")}},
		{ID: "b", Configured: true, List: []notify.Stream{st("b", "1"), st("b", "2")}},
	})
	got, _ := m.merge(t0.Add(15*time.Second), []providerStreams{
		{ID: "a", Configured: true, List: []notify.Stream{st("a", "3")}},
		{ID: "b", Configured: true, Err: errors.New("boom")},
	})
	if k := sessionKeys(got); k != "a:3,b:1,b:2" {
		t.Fatalf("merged = %s; want a fresh, b carried", k)
	}
	// Still within the bound, counted from b's last good list.
	got, _ = m.merge(t0.Add(streamCarry), []providerStreams{
		{ID: "a", Configured: true, List: []notify.Stream{st("a", "3")}},
		{ID: "b", Configured: true, Err: errors.New("boom")},
	})
	if k := sessionKeys(got); k != "a:3,b:1,b:2" {
		t.Fatalf("merged at the bound = %s; want b still carried", k)
	}
}

func TestMergeDropsAfterCarry(t *testing.T) {
	var m streamMerger
	m.merge(t0, []providerStreams{
		{ID: "a", Configured: true, List: []notify.Stream{st("a", "1")}},
		{ID: "b", Configured: true, List: []notify.Stream{st("b", "1")}},
	})
	failing := []providerStreams{
		{ID: "a", Configured: true, List: []notify.Stream{st("a", "1")}},
		{ID: "b", Configured: true, Err: errors.New("boom")},
	}
	m.merge(t0.Add(time.Minute), failing)
	got, _ := m.merge(t0.Add(streamCarry+time.Second), failing)
	if k := sessionKeys(got); k != "a:1" {
		t.Fatalf("merged after the bound = %s; want b gone", k)
	}
	// Gone for good: a later failure does not bring the old list back.
	got, _ = m.merge(t0.Add(streamCarry+2*time.Second), failing)
	if k := sessionKeys(got); k != "a:1" {
		t.Fatalf("merged later = %s; want b still gone", k)
	}
	// Back: its fresh list counts again.
	got, _ = m.merge(t0.Add(streamCarry+3*time.Second), []providerStreams{
		{ID: "a", Configured: true, List: []notify.Stream{st("a", "1")}},
		{ID: "b", Configured: true, List: []notify.Stream{st("b", "4")}},
	})
	if k := sessionKeys(got); k != "a:1,b:4" {
		t.Fatalf("merged once b is back = %s", k)
	}
}

func TestMergeUnconfiguredDropsAtOnce(t *testing.T) {
	var m streamMerger
	m.merge(t0, []providerStreams{
		{ID: "a", Configured: true, List: []notify.Stream{st("a", "1")}},
		{ID: "b", Configured: true, List: []notify.Stream{st("b", "1")}},
	})
	got, _ := m.merge(t0.Add(15*time.Second), []providerStreams{
		{ID: "a", Configured: true, List: []notify.Stream{st("a", "1")}},
		{ID: "b", Configured: false, List: []notify.Stream{st("b", "1")}},
	})
	if k := sessionKeys(got); k != "a:1" {
		t.Fatalf("merged = %s; want only a", k)
	}
	// Switched back on and failing at once: nothing left to carry.
	got, _ = m.merge(t0.Add(30*time.Second), []providerStreams{
		{ID: "a", Configured: true, List: []notify.Stream{st("a", "1")}},
		{ID: "b", Configured: true, Err: errors.New("boom")},
	})
	if k := sessionKeys(got); k != "a:1" {
		t.Fatalf("merged after re-enable = %s; want only a", k)
	}
}

// Service.fetchStreams reads each configured provider on its own: one
// failing, or failing only its sessions, is an Err for that provider.
func TestFetchStreamsPerProvider(t *testing.T) {
	a, b := twoProviders()
	c := &fakeProvider{id: "c", name: "Gamma", configured: true, err: errors.New("down")}
	d := &fakeProvider{id: "d", name: "Delta", configured: true, act: &providerActivity{
		Errors: map[string]string{"sessions": "no sessions"},
	}}
	off := &fakeProvider{id: "off", name: "Off"}
	h := mediaHarness(t, a, b, c, d, off)
	if !h.s.streamsConfigured() {
		t.Fatal("streamsConfigured = false with providers configured")
	}
	res := h.s.fetchStreams(context.Background())
	if len(res) != 5 {
		t.Fatalf("results = %+v; want one per provider", res)
	}
	byID := map[string]providerStreams{}
	for _, r := range res {
		byID[r.ID] = r
	}
	if !a.win().sessionsOnly || !b.win().sessionsOnly || a.fetches.Load() != 1 {
		t.Errorf("fetched with %+v, %d times; want sessions only, once", a.win(), a.fetches.Load())
	}
	if r := byID["a"]; !r.Configured || r.Err != nil || sessionKeys(r.List) != "a:1,a:2" {
		t.Errorf("a = %+v; want its sessions", r)
	}
	if r := byID["b"]; !r.Configured || r.Err != nil || sessionKeys(r.List) != "b:1" || r.List[0].Provider != "b" {
		t.Errorf("b = %+v", r)
	}
	if r := byID["c"]; !r.Configured || r.Err == nil {
		t.Errorf("c = %+v; want an error", r)
	}
	if r := byID["d"]; !r.Configured || r.Err == nil || r.Err.Error() != "no sessions" {
		t.Errorf("d = %+v; want the sessions error", r)
	}
	if r := byID["off"]; r.Configured || r.List != nil || r.Err != nil || off.fetches.Load() != 0 {
		t.Errorf("off = %+v, fetches %d; want not configured and not fetched", r, off.fetches.Load())
	}

	none := mediaHarness(t, off)
	if none.s.streamsConfigured() {
		t.Fatal("streamsConfigured = true with nothing configured")
	}
}

// A provider switched off while its fetch runs contributes nothing.
func TestFetchStreamsSwitchedOffMidFetch(t *testing.T) {
	a, b := twoProviders()
	b.gate = make(chan struct{})
	h := mediaHarness(t, a, b)
	go func() {
		for b.fetches.Load() == 0 {
			time.Sleep(time.Millisecond)
		}
		b.configured = false
		close(b.gate)
	}()
	res := h.s.fetchStreams(context.Background())
	for _, r := range res {
		if r.ID == "b" && r.Configured {
			t.Errorf("b = %+v; want not configured", r)
		}
		if r.ID == "a" && (!r.Configured || len(r.List) != 2) {
			t.Errorf("a = %+v", r)
		}
	}
}

// The watcher asks each server for its sessions only, never through the
// page cache: no history, additions or user list every cycle, and the page
// still gets its full view.
func TestFetchStreamsSessionsOnly(t *testing.T) {
	fp, fj := newFakePlex(t), newFakeJellyfin(t)
	h := jfHarness(t, fj)
	if w, _ := h.do(t, "PUT", "/api/integrations/plex", map[string]any{"url": fp.URL, "token": plexTok}); w.Code != 200 {
		t.Fatalf("put plex: %d %s", w.Code, w.Body)
	}
	fj.reset()
	fp.sessions.Store(0)
	fp.other.Store(0)

	res := h.s.fetchStreams(context.Background())
	for _, r := range res {
		if !r.Configured || r.Err != nil || len(r.List) != 2 {
			t.Errorf("%s = %+v; want its two sessions", r.ID, r)
		}
	}
	if fj.count("/Sessions") != 1 || fj.total() != 1 {
		t.Errorf("jellyfin requests %v; want /Sessions only", fj.calls)
	}
	if fp.sessions.Load() != 1 || fp.other.Load() != 0 {
		t.Errorf("plex requests: %d sessions, %d other; want sessions only", fp.sessions.Load(), fp.other.Load())
	}

	// The page is not served the watcher's sessions-only result.
	w, out := h.do(t, "GET", "/api/media/activity", nil)
	if w.Code != 200 {
		t.Fatalf("activity: %d %s", w.Code, w.Body)
	}
	if fj.count("/Sessions") != 2 || fj.count("/Items") != 2 || len(out["history"].([]any)) == 0 || len(out["recent"].([]any)) == 0 {
		t.Fatalf("page view after the watcher: calls %v, %v", fj.calls, out)
	}
}
