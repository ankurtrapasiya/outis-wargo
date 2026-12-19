// SPDX-License-Identifier: AGPL-3.0-only

package integrations

import (
	"context"
	"fmt"
	"time"

	"github.com/kushalpandya/wargo/internal/notify"
)

const (
	watchStreamsEvery = 15 * time.Second
	// maxETA is the longest ETA reported; longer is as good as unknown.
	maxETA = 30 * 24 * time.Hour
)

// SetNotify gives the watcher and the poller somewhere to report streams
// and downloads. Call it before Run; without it nothing is watched.
func (s *Service) SetNotify(c *notify.Center) {
	s.notify = c
	if c != nil {
		s.downloads = c
	}
}

// watchSource is what the watcher polls (the Service, or a fake in tests).
type watchSource interface {
	// streamsConfigured is true while any media server is set up.
	streamsConfigured() bool
	// fetchStreams reads each provider's streams.
	fetchStreams(ctx context.Context) []providerStreams
}

// watchSink is what the watcher reports to (*notify.Center).
type watchSink interface {
	Mode(cat notify.Category) notify.Mode
	SetDownloads(ctx context.Context, list []notify.Download)
	SetStreams(ctx context.Context, list []notify.Stream, quiet ...string)
	ResetDownloads()
	ResetStreams()
}

// watch polls the media servers for stream notifications, with or without
// a browser open. Transmission is polled by runPoller. One goroutine, so
// the Set calls are serialized.
func (s *Service) watch(ctx context.Context) {
	if s.notify == nil {
		return
	}
	runWatch(ctx, s, s.notify)
}

func runWatch(ctx context.Context, src watchSource, dst watchSink) {
	st := time.NewTicker(watchStreamsEvery)
	defer st.Stop()
	var m streamMerger
	pollStreams(ctx, src, dst, &m)
	for {
		select {
		case <-ctx.Done():
			return
		case <-st.C:
			pollStreams(ctx, src, dst, &m)
		}
	}
}

// pollStreams reports the media servers' sessions when any is set up and
// the category is on. While it does not poll, the next report is a
// baseline, so what started meanwhile is not pushed when polling resumes.
// m carries a failing provider's streams and makes each provider's first
// list its baseline; nothing is reported unless m.reportable says so, as
// an empty list would end every stream.
func pollStreams(ctx context.Context, src watchSource, dst watchSink, m *streamMerger) {
	if !src.streamsConfigured() || !anyOn(dst, notify.StreamStarted) {
		dst.ResetStreams()
		*m = streamMerger{}
		return
	}
	results := src.fetchStreams(ctx)
	if ctx.Err() != nil {
		return
	}
	// Every server switched off during the fetch: nothing to report.
	if !src.streamsConfigured() {
		dst.ResetStreams()
		*m = streamMerger{}
		return
	}
	if !m.reportable(results) {
		return
	}
	list, first := m.merge(time.Now(), results)
	dst.SetStreams(ctx, list, first...)
}

func anyOn(dst watchSink, cats ...notify.Category) bool {
	for _, c := range cats {
		if dst.Mode(c) != notify.ModeOff {
			return true
		}
	}
	return false
}

// downloadFields are the torrent fields toDownloads reads. They are also
// what the light snapshots hold, and autoRemove's finished() reads
// hashString, status, percentDone and error from those, so these must stay.
var downloadFields = []string{
	"hashString", "name", "status", "percentDone", "rateDownload", "eta", "error", "errorString", "addedDate",
}

// toDownloads maps Transmission's statuses to the notify ones.
func toDownloads(ts []TorrentView) []notify.Download {
	out := make([]notify.Download, 0, len(ts))
	for _, t := range ts {
		d := notify.Download{
			Hash: t.Hash, Name: t.Name, Percent: t.PercentDone, RateDown: float64(t.RateDownload),
		}
		switch t.Status {
		case "downloading":
			d.Status = "downloading"
		case "check-wait", "checking":
			d.Status = "checking"
		case "download-wait":
			d.Status = "queued"
		case "seed-wait", "seeding":
			d.Status = "seeding"
		default:
			d.Status = "stopped"
			if t.PercentDone >= 1 {
				d.Status = "done"
			}
		}
		// Transmission sends -1 or -2 when it can't tell.
		if t.ETA > 0 && t.ETA <= int64(maxETA/time.Second) {
			d.ETA = time.Duration(t.ETA) * time.Second
		}
		// 2 is a tracker error, 3 a local error; 1 (tracker warning) is
		// common and clears itself, so it isn't one.
		if t.Error == 2 || t.Error == 3 {
			d.Error = t.ErrorString
			if d.Error == "" {
				d.Error = fmt.Sprintf("Transmission error %d", t.Error)
			}
		}
		if t.AddedDate > 0 {
			d.Added = time.Unix(t.AddedDate, 0)
		}
		out = append(out, d)
	}
	return out
}

// toStreams titles each session like "Alex is watching Severance S2 E4"
// ("Alex is listening to" for music).
func toStreams(ss []MediaSession) []notify.Stream {
	out := make([]notify.Stream, 0, len(ss))
	for _, p := range ss {
		what := p.Title
		switch {
		case p.Type == "episode" && p.GrandparentTitle != "":
			what = fmt.Sprintf("%s S%d E%d", p.GrandparentTitle, p.ParentIndex, p.Index)
		case p.Type == "movie" && p.Year > 0:
			what = fmt.Sprintf("%s (%d)", p.Title, p.Year)
		}
		title := what
		if p.User != "" {
			verb := " is watching "
			if p.Type == "track" {
				verb = " is listening to "
			}
			title = p.User + verb + what
		}
		player := p.Player
		if player == "" {
			player = p.Product
		}
		out = append(out, notify.Stream{
			Provider: p.Provider, SessionKey: p.SessionKey, User: p.User, ItemKey: p.ItemKey, ShowKey: p.ShowKey,
			Title: title, Player: player, State: p.State,
			ViewOffset: time.Duration(p.ViewOffset) * time.Millisecond,
			Duration:   time.Duration(p.Duration) * time.Millisecond,
		})
	}
	return out
}
