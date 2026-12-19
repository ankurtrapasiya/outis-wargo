// SPDX-License-Identifier: AGPL-3.0-only

package integrations

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/kushalpandya/wargo/internal/config"
	"github.com/kushalpandya/wargo/internal/integrations/transmission/transmissiontest"
	"github.com/kushalpandya/wargo/internal/notify"
)

func TestToDownloads(t *testing.T) {
	ts := []TorrentView{
		{Hash: "a", Name: "A", Status: "downloading", PercentDone: 0.25, RateDownload: 2048, ETA: 90, AddedDate: 1700000000},
		{Hash: "b", Name: "B", Status: "check-wait", ETA: -1},
		{Hash: "c", Name: "C", Status: "checking", ETA: -2},
		{Hash: "d", Name: "D", Status: "download-wait", ETA: 31 * 24 * 3600},
		{Hash: "e", Name: "E", Status: "seed-wait", PercentDone: 1},
		{Hash: "f", Name: "F", Status: "seeding", PercentDone: 1},
		{Hash: "g", Name: "G", Status: "stopped", PercentDone: 0.5, Error: 3, ErrorString: "No data found"},
		{Hash: "h", Name: "H", Status: "stopped", PercentDone: 1},
		{Hash: "i", Name: "I", Status: "downloading", Error: 1, ErrorString: "Could not connect to tracker"},
		{Hash: "j", Name: "J", Status: "downloading", Error: 2, ErrorString: "Torrent not registered"},
	}
	got := toDownloads(ts)
	want := []notify.Download{
		{Hash: "a", Name: "A", Status: "downloading", Percent: 0.25, RateDown: 2048, ETA: 90 * time.Second, Added: time.Unix(1700000000, 0)},
		{Hash: "b", Name: "B", Status: "checking"},
		{Hash: "c", Name: "C", Status: "checking"},
		{Hash: "d", Name: "D", Status: "queued"},
		{Hash: "e", Name: "E", Status: "seeding", Percent: 1},
		{Hash: "f", Name: "F", Status: "seeding", Percent: 1},
		{Hash: "g", Name: "G", Status: "stopped", Percent: 0.5, Error: "No data found"},
		{Hash: "h", Name: "H", Status: "done", Percent: 1},
		{Hash: "i", Name: "I", Status: "downloading"},
		{Hash: "j", Name: "J", Status: "downloading", Error: "Torrent not registered"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d downloads, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: got %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestToStreams(t *testing.T) {
	ss := []MediaSession{
		{Provider: "plex", SessionKey: "plex:1", ItemKey: "plex:40", ShowKey: "plex:10", Type: "episode", Title: "Hello, Ms. Cobel",
			GrandparentTitle: "Severance", ParentIndex: 2, Index: 4, User: "Alex", Player: "Apple TV",
			Product: "Plex for Apple TV", State: "paused", ViewOffset: 61000, Duration: 3000000},
		{Provider: "plex", SessionKey: "plex:2", ItemKey: "plex:50", Type: "movie", Title: "Arrival", Year: 2016, Product: "Plex Web", State: "playing"},
		{Provider: "plex", SessionKey: "plex:3", ItemKey: "plex:60", Type: "movie", Title: "Home Video", User: "Sam"},
		{Provider: "plex", SessionKey: "plex:4", ItemKey: "plex:70", Type: "track", Title: "Song", User: "Sam", Player: "Phone"},
	}
	got := toStreams(ss)
	want := []notify.Stream{
		{Provider: "plex", SessionKey: "plex:1", User: "Alex", ItemKey: "plex:40", ShowKey: "plex:10", Title: "Alex is watching Severance S2 E4",
			Player: "Apple TV", State: "paused", ViewOffset: 61 * time.Second, Duration: 50 * time.Minute},
		{Provider: "plex", SessionKey: "plex:2", ItemKey: "plex:50", Title: "Arrival (2016)", Player: "Plex Web", State: "playing"},
		{Provider: "plex", SessionKey: "plex:3", User: "Sam", ItemKey: "plex:60", Title: "Sam is watching Home Video"},
		{Provider: "plex", SessionKey: "plex:4", User: "Sam", ItemKey: "plex:70", Title: "Sam is listening to Song", Player: "Phone"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d streams, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: got %+v, want %+v", i, got[i], want[i])
		}
	}
}

type fakeWatchSource struct {
	configured bool
	stErr      error
	stFetch    int
	// results is what fetchStreams returns (one configured provider with
	// no streams when nil); stErr makes every provider fail.
	results []providerStreams
	// during runs inside fetchStreams, as if it happened mid-fetch.
	during func()
}

func (f *fakeWatchSource) streamsConfigured() bool { return f.configured }
func (f *fakeWatchSource) fetchStreams(context.Context) []providerStreams {
	f.stFetch++
	if f.during != nil {
		f.during()
	}
	res := f.results
	if res == nil {
		res = []providerStreams{{ID: "plex", Configured: true}}
	}
	out := make([]providerStreams, len(res))
	for i, r := range res {
		r.Configured = r.Configured && f.configured
		if f.stErr != nil {
			r.Err = f.stErr
		}
		out[i] = r
	}
	return out
}

type fakeWatchSink struct {
	modes                 map[notify.Category]notify.Mode
	setDls, setStream     int
	resetDls, resetStream int
	streams               []notify.Stream
	// quiet is the providers whose list was a baseline in the last Set.
	quiet string
}

func (f *fakeWatchSink) Mode(c notify.Category) notify.Mode {
	if m, ok := f.modes[c]; ok {
		return m
	}
	return notify.ModePush
}
func (f *fakeWatchSink) SetDownloads(context.Context, []notify.Download) { f.setDls++ }
func (f *fakeWatchSink) SetStreams(_ context.Context, list []notify.Stream, quiet ...string) {
	f.setStream++
	f.streams = list
	f.quiet = strings.Join(quiet, ",")
}
func (f *fakeWatchSink) ResetDownloads() { f.resetDls++ }
func (f *fakeWatchSink) ResetStreams()   { f.resetStream++ }

func TestWatchStreamsSkipsOnError(t *testing.T) {
	ctx := context.Background()
	src := &fakeWatchSource{configured: true, stErr: errors.New("boom")}
	dst := &fakeWatchSink{}
	var m streamMerger
	pollStreams(ctx, src, dst, &m)
	if src.stFetch != 1 || dst.setStream != 0 {
		t.Fatalf("after a failed fetch: fetches %d, Set %d; want 1, 0", src.stFetch, dst.setStream)
	}
	src.stErr = nil
	pollStreams(ctx, src, dst, &m)
	if dst.setStream != 1 {
		t.Fatalf("Set calls after a good fetch = %d; want 1", dst.setStream)
	}

	// Category Off, or no media server set up: no fetch.
	dst.modes = map[notify.Category]notify.Mode{notify.StreamStarted: notify.ModeOff}
	pollStreams(ctx, src, dst, &m)
	dst.modes[notify.StreamStarted] = notify.ModeApp
	src.configured = false
	pollStreams(ctx, src, dst, &m)
	if src.stFetch != 2 {
		t.Fatalf("fetches while off or unconfigured = %d; want 2 in total", src.stFetch)
	}
}

// A poll skipped because the category is Off or no media server is set up
// makes the next report a baseline; a failed fetch does not.
func TestWatchStreamsSkipResetsBaseline(t *testing.T) {
	ctx := context.Background()
	src := &fakeWatchSource{configured: true, stErr: errors.New("boom")}
	dst := &fakeWatchSink{}
	var m streamMerger
	pollStreams(ctx, src, dst, &m)
	src.stErr = nil
	pollStreams(ctx, src, dst, &m)
	if dst.resetStream != 0 {
		t.Fatalf("resets while polling = %d; want 0", dst.resetStream)
	}
	dst.modes = map[notify.Category]notify.Mode{notify.StreamStarted: notify.ModeOff}
	pollStreams(ctx, src, dst, &m)
	if dst.resetStream != 1 {
		t.Fatalf("resets while Off = %d; want 1", dst.resetStream)
	}
	dst.modes = nil
	src.configured = false
	pollStreams(ctx, src, dst, &m)
	if dst.resetStream != 2 {
		t.Fatalf("resets while not set up = %d; want 2", dst.resetStream)
	}
}

// With several providers, one failing still reports the others (the failed
// one carried); every one failing reports nothing.
func TestWatchStreamsMergesProviders(t *testing.T) {
	ctx := context.Background()
	src := &fakeWatchSource{configured: true, results: []providerStreams{
		{ID: "plex", Configured: true, List: []notify.Stream{st("plex", "1")}},
		{ID: "jellyfin", Configured: true, List: []notify.Stream{st("jellyfin", "1")}},
	}}
	dst := &fakeWatchSink{}
	var m streamMerger
	pollStreams(ctx, src, dst, &m)
	if dst.setStream != 1 || sessionKeys(dst.streams) != "plex:1,jellyfin:1" {
		t.Fatalf("Set %d with %s; want both providers", dst.setStream, sessionKeys(dst.streams))
	}
	src.results[0] = providerStreams{ID: "plex", Configured: true, List: []notify.Stream{st("plex", "2")}}
	src.results[1] = providerStreams{ID: "jellyfin", Configured: true, Err: errors.New("boom")}
	pollStreams(ctx, src, dst, &m)
	if dst.setStream != 2 || sessionKeys(dst.streams) != "plex:2,jellyfin:1" {
		t.Fatalf("Set %d with %s; want plex fresh and jellyfin carried", dst.setStream, sessionKeys(dst.streams))
	}
	src.results[0].Err = errors.New("boom")
	pollStreams(ctx, src, dst, &m)
	if dst.setStream != 2 {
		t.Fatalf("Set calls when every provider failed = %d; want still 2", dst.setStream)
	}
	// Plex switched off while Jellyfin fails: Plex's streams end at once,
	// Jellyfin's are carried.
	src.results[0] = providerStreams{ID: "plex", Configured: false}
	pollStreams(ctx, src, dst, &m)
	if dst.setStream != 3 || sessionKeys(dst.streams) != "jellyfin:1" {
		t.Fatalf("Set %d with %s; want only the carried jellyfin", dst.setStream, sessionKeys(dst.streams))
	}
	// Nothing left to end: no provider loading reports nothing again.
	pollStreams(ctx, src, dst, &m)
	if dst.setStream != 3 {
		t.Fatalf("Set calls = %d; want still 3", dst.setStream)
	}
}

// Each provider's first good list since it was switched on (or since the
// watcher started or reset) is a baseline, even when another provider has
// already reported.
func TestWatchStreamsProviderBaseline(t *testing.T) {
	ctx := context.Background()
	plex := func() providerStreams {
		return providerStreams{ID: "plex", Configured: true, List: []notify.Stream{st("plex", "1")}}
	}
	jf := func(keys ...string) providerStreams {
		r := providerStreams{ID: "jellyfin", Configured: true}
		for _, k := range keys {
			r.List = append(r.List, st("jellyfin", k))
		}
		return r
	}
	src := &fakeWatchSource{configured: true, results: []providerStreams{plex(), {ID: "jellyfin", Configured: true, Err: errors.New("boom")}}}
	dst := &fakeWatchSink{}
	var m streamMerger
	pollStreams(ctx, src, dst, &m)
	if dst.quiet != "plex" {
		t.Fatalf("first cycle quiet = %q; want plex", dst.quiet)
	}
	pollStreams(ctx, src, dst, &m)
	if dst.quiet != "" {
		t.Fatalf("plex again quiet = %q; want none", dst.quiet)
	}
	// Jellyfin loads after failing, with a session already playing.
	src.results[1] = jf("1")
	pollStreams(ctx, src, dst, &m)
	if dst.quiet != "jellyfin" || sessionKeys(dst.streams) != "plex:1,jellyfin:1" {
		t.Fatalf("jellyfin's first list: quiet %q, streams %s", dst.quiet, sessionKeys(dst.streams))
	}
	// A later new Jellyfin session is not a baseline.
	src.results[1] = jf("1", "2")
	pollStreams(ctx, src, dst, &m)
	if dst.quiet != "" {
		t.Fatalf("later jellyfin list quiet = %q; want none", dst.quiet)
	}
	// A failure inside the carry does not make the next list a baseline.
	src.results[1] = providerStreams{ID: "jellyfin", Configured: true, Err: errors.New("boom")}
	pollStreams(ctx, src, dst, &m)
	src.results[1] = jf("1", "2")
	pollStreams(ctx, src, dst, &m)
	if dst.quiet != "" {
		t.Fatalf("jellyfin back within the carry: quiet = %q; want none", dst.quiet)
	}
	// Disabled, then enabled again: a fresh baseline.
	src.results[1] = providerStreams{ID: "jellyfin", Configured: false}
	pollStreams(ctx, src, dst, &m)
	src.results[1] = jf("1", "3")
	pollStreams(ctx, src, dst, &m)
	if dst.quiet != "jellyfin" {
		t.Fatalf("re-enabled jellyfin quiet = %q; want jellyfin", dst.quiet)
	}

	// A baseline reset (category Off) makes every provider's next list one.
	dst.modes = map[notify.Category]notify.Mode{notify.StreamStarted: notify.ModeOff}
	pollStreams(ctx, src, dst, &m)
	dst.modes = nil
	pollStreams(ctx, src, dst, &m)
	if dst.quiet != "plex,jellyfin" {
		t.Fatalf("after a reset quiet = %q; want plex,jellyfin", dst.quiet)
	}
}

type countingSink struct {
	fakeWatchSink
	lists [][]notify.Download
}

func (c *countingSink) SetDownloads(_ context.Context, list []notify.Download) {
	c.setDls++
	c.lists = append(c.lists, list)
}

func newWatchHarness(t *testing.T) (*harness, *transmissiontest.Fake) {
	t.Helper()
	ft := transmissiontest.New("kushal", "s3cret")
	t.Cleanup(ft.Close)
	ft.AddTorrent("debian.iso", 4, 0.5)
	cfg := config.Config{}
	cfg.Integrations.Transmission = config.Transmission{URL: ft.RPCURL(), Username: "kushal", Password: "s3cret"}
	return newHarness(t, cfg), ft
}
