// SPDX-License-Identifier: AGPL-3.0-only

package integrations

import (
	"cmp"
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kushalpandya/wargo/internal/httpx"
	"github.com/kushalpandya/wargo/internal/integrations/jellyfin"
)

const (
	// jellyfinMaxUsers is how many users' history is read (enabled users,
	// in list order); jellyfinParallel how many of those reads run at once.
	jellyfinMaxUsers = 25
	jellyfinParallel = 4
)

// jellyfinProvider is Jellyfin behind the media API. Jellyfin keeps watch
// history per user, so history is read for each enabled user and merged.
type jellyfinProvider struct {
	serverProvider

	// users of the server usersKey, fetched at usersAt.
	mu       sync.Mutex
	users    []jellyfin.User
	usersAt  time.Time
	usersKey string
}

var jellyfinThumbRe = regexp.MustCompile(`^/Items/([0-9a-f]{32})/Images/Primary$`)

func (p *jellyfinProvider) ValidThumb(path string) bool { return jellyfinThumbRe.MatchString(path) }

// jellyfinID normalises an id to lower case without dashes, as some
// endpoints send ids dashed or upper case.
func jellyfinID(id string) string { return strings.ToLower(strings.ReplaceAll(id, "-", "")) }

// jellyfinThumb is the poster path of an item id, normalised to 32 lower
// case hex digits; "" for an id that is not one.
func jellyfinThumb(id string) string {
	t := "/Items/" + jellyfinID(id) + "/Images/Primary"
	if jellyfinThumbRe.MatchString(t) {
		return t
	}
	return ""
}

func (p *jellyfinProvider) Photo(ctx context.Context, path string, width int) ([]byte, string, error) {
	m := jellyfinThumbRe.FindStringSubmatch(path)
	if m == nil {
		return nil, "", httpx.BadRequest("invalid image path")
	}
	c, err := p.s.jellyfinClient(p.s.effectiveMedia(p.ms))
	if err != nil {
		return nil, "", err
	}
	return c.Photo(ctx, m[1], width)
}

// jellyfinKey namespaces Jellyfin ids; an empty id stays empty. Ids are
// normalised (jellyfinID), so a key is the same whichever endpoint it came
// from.
func jellyfinKey(ids ...string) string {
	norm := make([]string, len(ids))
	for i, id := range ids {
		if id == "" {
			return ""
		}
		norm[i] = jellyfinID(id)
	}
	return "jellyfin:" + strings.Join(norm, ":")
}

// cachedUsers returns the users of server key, fetched again after
// mediaUsersTTL. A failed fetch falls back to the stale list.
func (p *jellyfinProvider) cachedUsers(ctx context.Context, c *jellyfin.Client, key string) ([]jellyfin.User, error) {
	now := p.s.now()
	p.mu.Lock()
	users, fresh := p.users, p.usersKey == key && p.users != nil && now.Sub(p.usersAt) <= mediaUsersTTL
	if p.usersKey != key {
		users = nil // another server: its users don't apply
	}
	p.mu.Unlock()
	if fresh {
		return users, nil
	}
	list, err := c.Users(ctx)
	if err != nil {
		if users != nil {
			return users, nil
		}
		return nil, err
	}
	p.mu.Lock()
	p.users, p.usersAt, p.usersKey = list, now, key
	p.mu.Unlock()
	return list, nil
}

// Fetch reads sessions, the history of each enabled user (the first
// jellyfinMaxUsers) and the additions seen by the first enabled
// administrator (else the first enabled user). The page view costs at most
// users + 3 requests: sessions, the user list while stale, one history per
// user and one for additions. sessionsOnly reads the sessions alone.
func (p *jellyfinProvider) Fetch(ctx context.Context, win mediaWindow) (*providerActivity, error) {
	s := p.s
	st := s.effectiveMedia(p.ms)
	c, err := s.jellyfinClient(st)
	if err != nil {
		return nil, err
	}
	if win.sessionsOnly {
		ss, err := c.Sessions(ctx)
		if err != nil {
			return nil, err
		}
		return &providerActivity{Sessions: jellyfinSessions(ss), WebURL: webURL(st.URL)}, nil
	}

	var (
		wg        sync.WaitGroup
		ss        []jellyfin.Session
		ssErr     error
		rs        []jellyfin.Item
		rErr      error
		truncated bool
	)
	wg.Go(func() { ss, ssErr = c.Sessions(ctx) })

	users, uErr := p.cachedUsers(ctx, c, st.key())
	var enabled []jellyfin.User
	for _, u := range users {
		if !u.Disabled {
			enabled = append(enabled, u)
		}
	}
	queried := enabled[:min(len(enabled), jellyfinMaxUsers)]
	if len(enabled) > 0 {
		viewer := enabled[0]
		if i := slices.IndexFunc(enabled, func(u jellyfin.User) bool { return u.Admin }); i >= 0 {
			viewer = enabled[i]
		}
		wg.Go(func() { rs, truncated, rErr = c.Recent(ctx, viewer.ID, win.n, win.from, win.to) })
	}

	type userHistory struct {
		items     []jellyfin.Item
		truncated bool
		err       error
	}
	hs := make([]userHistory, len(queried))
	sem := make(chan struct{}, jellyfinParallel)
	for i, u := range queried {
		wg.Go(func() {
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				hs[i].err = ctx.Err()
				return
			}
			defer func() { <-sem }()
			hs[i].items, hs[i].truncated, hs[i].err = c.History(ctx, u.ID, win.n, win.from, win.to)
		})
	}
	wg.Wait()

	// History: merged newest first. Users that failed are an error; the
	// user cap and page-capped searches are notes.
	history := []MediaItem{}
	var hErr, firstErr error
	var notes, problems []string
	failed, truncatedUsers := 0, 0
	for i, h := range hs {
		if h.err != nil {
			failed++
			firstErr = cmp.Or(firstErr, h.err)
			continue
		}
		if h.truncated {
			truncatedUsers++
		}
		u := queried[i]
		for _, it := range h.items {
			v := jellyfinItem(it, jellyfinKey(u.ID, it.ID), it.PlayedAt)
			v.User = u.Name
			history = append(history, v)
		}
	}
	switch {
	case uErr != nil:
		hErr, rErr = uErr, uErr
	case failed > 0 && failed == len(queried):
		hErr = firstErr
	case failed > 0:
		problems = append(problems, "Could not read the history of "+plural(failed, "user")+".")
	}
	if len(enabled) > jellyfinMaxUsers {
		notes = append(notes, "History shows the first "+strconv.Itoa(jellyfinMaxUsers)+" of "+strconv.Itoa(len(enabled))+" users.")
	}
	if truncatedUsers > 0 {
		notes = append(notes, "Older plays of "+plural(truncatedUsers, "user")+" may be missing.")
	}
	if ssErr != nil && hErr != nil && rErr != nil {
		return nil, ssErr
	}
	slices.SortStableFunc(history, func(a, b MediaItem) int { return cmp.Compare(b.At, a.At) })
	history = history[:min(len(history), win.n)]

	out := &providerActivity{Sessions: jellyfinSessions(ss), WebURL: webURL(st.URL), Truncated: truncated}
	errs := map[string]string{}
	if ssErr != nil {
		errs["sessions"] = jellyfinErrString(ssErr)
	}
	if hErr != nil {
		errs["history"] = jellyfinErrString(hErr)
	} else {
		out.History = history
		if len(problems) > 0 {
			errs["history"] = strings.Join(problems, " ")
		}
		if len(notes) > 0 {
			out.Notes = map[string]string{"history": strings.Join(notes, " ")}
		}
	}
	if rErr != nil {
		errs["recent"] = jellyfinErrString(rErr)
	}
	if len(errs) > 0 {
		out.Errors = errs
	}
	for _, it := range rs {
		out.Recent = append(out.Recent, jellyfinItem(it, jellyfinKey(it.ID), it.AddedAt))
	}
	return out, nil
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return strconv.Itoa(n) + " " + what + "s"
}

// jellyfinType maps Jellyfin item types to the media API's (Plex's) names.
func jellyfinType(t string) string {
	switch t {
	case "Movie":
		return "movie"
	case "Episode":
		return "episode"
	case "Audio":
		return "track"
	case "Season":
		return "season"
	case "Series":
		return "show"
	case "MusicAlbum":
		return "album"
	}
	return strings.ToLower(t)
}

// jellyfinParents places an item's parent titles as Plex does: an
// episode's season and show, a season's show, a track's album and artist,
// an album's artist.
func jellyfinParents(it jellyfin.Item) (parent, grandparent string) {
	switch it.Type {
	case "Episode":
		return it.SeasonName, it.SeriesName
	case "Season":
		return it.SeriesName, ""
	case "Audio":
		return it.Album, it.AlbumArtist
	case "MusicAlbum":
		return it.AlbumArtist, ""
	}
	return "", ""
}

// jellyfinItem is it as a history entry or addition at time at.
func jellyfinItem(it jellyfin.Item, key string, at time.Time) MediaItem {
	v := MediaItem{
		Provider: "jellyfin", Key: key, Type: jellyfinType(it.Type), Title: it.Name,
		ParentIndex: int64(it.ParentIndex), Index: int64(it.Index), Year: int64(it.Year),
		Thumb: jellyfinThumb(it.Poster()),
	}
	v.ParentTitle, v.GrandparentTitle = jellyfinParents(it)
	switch it.Type {
	case "Season", "Series", "MusicAlbum":
		v.LeafCount = int64(it.ChildCount)
	}
	if !at.IsZero() {
		v.At = at.Unix()
	}
	return v
}

// jellyfinSessions are Jellyfin's active streams in the media API's shape.
func jellyfinSessions(ss []jellyfin.Session) []MediaSession {
	out := make([]MediaSession, 0, len(ss))
	for _, v := range ss {
		out = append(out, jellyfinSession(v))
	}
	return out
}

// jellyfinSession is an active stream. Jellyfin's session id belongs to the
// client and outlives a playback, so the session key joins it with the
// item: another title on the same device is another stream (autoplay to
// the next episode still carries on, by user and show).
func jellyfinSession(s jellyfin.Session) MediaSession {
	it := s.Item
	v := MediaSession{
		Provider: "jellyfin", SessionKey: jellyfinKey(s.ID, it.ID), ItemKey: jellyfinKey(it.ID),
		Type: jellyfinType(it.Type), Title: it.Name,
		ParentIndex: int64(it.ParentIndex), Index: int64(it.Index), Year: int64(it.Year),
		ViewOffset: s.PositionTicks / jellyfin.TicksPerMillisecond, Duration: s.RunTimeTicks / jellyfin.TicksPerMillisecond,
		User: s.UserName, Player: s.DeviceName, Product: s.Client, State: "playing", Local: s.Local,
		Decision: "directplay", Thumb: jellyfinThumb(it.Poster()),
	}
	if s.Paused {
		v.State = "paused"
	}
	switch s.PlayMethod {
	case "Transcode":
		v.Decision = "transcode"
	case "DirectStream":
		v.Decision = "directstream"
	}
	v.ParentTitle, v.GrandparentTitle = jellyfinParents(it)
	if it.Type == "Episode" {
		v.ShowKey = jellyfinKey(it.SeriesID)
	}
	return v
}
