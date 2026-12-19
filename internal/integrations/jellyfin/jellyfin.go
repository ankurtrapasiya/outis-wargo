// SPDX-License-Identifier: AGPL-3.0-only

// Package jellyfin is a small read-only client for a Jellyfin server: server
// identity, users, active sessions, watch history, recently added items and
// poster images. The token travels only in the Authorization header.
package jellyfin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/kushalpandya/wargo/internal/netx"
)

const (
	maxResponse = 4 << 20
	// MaxPhoto bounds a proxied poster.
	MaxPhoto = 1 << 20
)

var (
	ErrUnauthorized = errors.New("jellyfin: token rejected")
	ErrNotImage     = errors.New("jellyfin: not an image")
	// ErrNotJellyfin: the server answers as another product (Emby).
	ErrNotJellyfin = errors.New("jellyfin: not a Jellyfin server")
)

// Client calls one Jellyfin server.
type Client struct {
	BaseURL string
	Token   string
	HTTP    *http.Client
}

// transport is shared so clients built per request reuse connections.
var transport = netx.NewTransport(8 * time.Second)

func New(baseURL, token string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		Token:   token,
		// The token is a custom header, which net/http would forward on a
		// cross-host redirect: only follow redirects within the host.
		HTTP: &http.Client{Timeout: 8 * time.Second, Transport: transport, CheckRedirect: netx.SameHostRedirects(3)},
	}
}

var tokenRe = regexp.MustCompile(`(?i)((?:\btoken|api_?key)\s*[=:]\s*"?)[^"&\s,]+`)

// Redact removes a token from a message (the client never puts it in a
// URL, but a server error might echo it).
func Redact(s string) string { return tokenRe.ReplaceAllString(s, "${1}[redacted]") }

// request sends GET path with an already encoded query.
func (c *Client) request(ctx context.Context, path, query string, withToken bool) (*http.Response, error) {
	u := c.BaseURL + path
	if query != "" {
		u += "?" + query
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if withToken {
		req.Header.Set("Authorization", `MediaBrowser Token="`+c.Token+`"`)
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("jellyfin: %w", netx.StripURL(err))
	}
	if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
		netx.Drain(res)
		return nil, ErrUnauthorized
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		netx.Drain(res)
		return nil, fmt.Errorf("jellyfin: unexpected HTTP %d", res.StatusCode)
	}
	return res, nil
}

func (c *Client) get(ctx context.Context, path, query string, withToken bool, out any) error {
	res, err := c.request(ctx, path, query, withToken)
	if err != nil {
		return err
	}
	defer netx.Drain(res)
	b, err := netx.ReadLimited(res.Body, maxResponse)
	if err != nil {
		return fmt.Errorf("jellyfin: %w", netx.StripURL(err))
	}
	if err := json.Unmarshal(b, out); err != nil {
		return errors.New("jellyfin: invalid response (is this a Jellyfin server?)")
	}
	return nil
}

// Identity returns the server version (GET /System/Info/Public, no token
// needed). A server that is not Jellyfin (Emby answers the same API) is
// ErrNotJellyfin.
func (c *Client) Identity(ctx context.Context) (string, error) {
	var out struct {
		ID          string `json:"Id"`
		Version     string `json:"Version"`
		ProductName string `json:"ProductName"`
	}
	if err := c.get(ctx, "/System/Info/Public", "", false, &out); err != nil {
		return "", err
	}
	if out.ID == "" && out.Version == "" {
		return "", errors.New("jellyfin: this does not look like a Jellyfin server")
	}
	if out.ProductName != "Jellyfin Server" {
		return "", ErrNotJellyfin
	}
	return out.Version, nil
}

// Check returns the version and verifies the token (GET /System/Info). A
// server that is not Jellyfin is not sent the token.
func (c *Client) Check(ctx context.Context) (string, error) {
	v, err := c.Identity(ctx)
	if err != nil {
		return "", err
	}
	var out struct {
		Version string `json:"Version"`
	}
	if err := c.get(ctx, "/System/Info", "", true, &out); err != nil {
		return v, err
	}
	if out.Version != "" {
		v = out.Version
	}
	return v, nil
}

// User is a Jellyfin account.
type User struct {
	ID, Name        string
	Disabled, Admin bool
}

// Users lists enabled accounts (GET /Users?isDisabled=false).
func (c *Client) Users(ctx context.Context) ([]User, error) {
	var out []struct {
		ID     string `json:"Id"`
		Name   string `json:"Name"`
		Policy struct {
			IsDisabled      bool `json:"IsDisabled"`
			IsAdministrator bool `json:"IsAdministrator"`
		} `json:"Policy"`
	}
	if err := c.get(ctx, "/Users", "isDisabled=false", true, &out); err != nil {
		return nil, err
	}
	users := make([]User, 0, len(out))
	for _, u := range out {
		users = append(users, User{ID: u.ID, Name: u.Name, Disabled: u.Policy.IsDisabled, Admin: u.Policy.IsAdministrator})
	}
	return users, nil
}

// Item is the subset of a Jellyfin library item we use.
type Item struct {
	ID, Type, Name       string
	SeriesName, SeriesID string
	SeasonName           string
	// Album and AlbumArtist name a track's album and an album's or track's
	// artist.
	Album, AlbumArtist string
	// SeriesPrimaryImageTag and AlbumPrimaryImageTag are set when the series
	// or album has a primary image.
	SeriesPrimaryImageTag, AlbumID, AlbumPrimaryImageTag string
	ParentIndex, Index, Year                             int
	PlayedAt, AddedAt                                    time.Time
	ChildCount                                           int
}

// Poster is the id of the item whose primary image to show: the series for
// an episode or season that has a series image, the album for a track that
// has an album image, else the item itself.
func (i Item) Poster() string {
	switch i.Type {
	case "Episode", "Season":
		if i.SeriesID != "" && i.SeriesPrimaryImageTag != "" {
			return i.SeriesID
		}
	case "Audio":
		if i.AlbumID != "" && i.AlbumPrimaryImageTag != "" {
			return i.AlbumID
		}
	}
	return i.ID
}

// Session is an active stream.
type Session struct {
	ID, UserName, Client, DeviceName string
	Local, Paused                    bool
	PositionTicks, RunTimeTicks      int64
	PlayMethod                       string
	Item                             Item
}

// TicksPerMillisecond converts Jellyfin ticks (100 ns) to milliseconds.
const TicksPerMillisecond = 10000

// lenientTime parses an RFC 3339 string (Jellyfin emits up to 7 fractional
// digits), or one without an offset as UTC; an unparsable or missing value
// is the zero time.
type lenientTime time.Time

func (t *lenientTime) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) != nil || s == "" {
		return nil
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.9999999"} {
		if v, err := time.Parse(layout, s); err == nil {
			*t = lenientTime(v)
			return nil
		}
	}
	return nil
}

type dto struct {
	ID                    string      `json:"Id"`
	Type                  string      `json:"Type"`
	Name                  string      `json:"Name"`
	SeriesName            string      `json:"SeriesName"`
	SeriesID              string      `json:"SeriesId"`
	SeasonName            string      `json:"SeasonName"`
	Album                 string      `json:"Album"`
	AlbumArtist           string      `json:"AlbumArtist"`
	SeriesPrimaryImageTag string      `json:"SeriesPrimaryImageTag"`
	AlbumID               string      `json:"AlbumId"`
	AlbumPrimaryImageTag  string      `json:"AlbumPrimaryImageTag"`
	ParentIndexNumber     int         `json:"ParentIndexNumber"`
	IndexNumber           int         `json:"IndexNumber"`
	ProductionYear        int         `json:"ProductionYear"`
	DateCreated           lenientTime `json:"DateCreated"`
	DateLastMediaAdded    lenientTime `json:"DateLastMediaAdded"`
	ChildCount            int         `json:"ChildCount"`
	RunTimeTicks          int64       `json:"RunTimeTicks"`
	UserData              *struct {
		LastPlayedDate lenientTime `json:"LastPlayedDate"`
	} `json:"UserData"`
}

func (d dto) item() Item {
	it := Item{
		ID: d.ID, Type: d.Type, Name: d.Name,
		SeriesName: d.SeriesName, SeriesID: d.SeriesID, SeasonName: d.SeasonName,
		Album: d.Album, AlbumArtist: d.AlbumArtist,
		SeriesPrimaryImageTag: d.SeriesPrimaryImageTag, AlbumID: d.AlbumID, AlbumPrimaryImageTag: d.AlbumPrimaryImageTag,
		ParentIndex: d.ParentIndexNumber, Index: d.IndexNumber, Year: d.ProductionYear,
		AddedAt: time.Time(d.DateCreated), ChildCount: d.ChildCount,
	}
	// A series or season grouped in the additions may have been created
	// long ago: when it last gained an episode is when it was added.
	if last := time.Time(d.DateLastMediaAdded); !last.IsZero() && (d.Type == "Series" || d.Type == "Season") {
		it.AddedAt = last
	}
	if d.UserData != nil {
		it.PlayedAt = time.Time(d.UserData.LastPlayedDate)
	}
	return it
}

// Sessions lists active streams (GET /Sessions): only entries that are
// playing something.
func (c *Client) Sessions(ctx context.Context) ([]Session, error) {
	var out []struct {
		ID             string `json:"Id"`
		UserName       string `json:"UserName"`
		Client         string `json:"Client"`
		DeviceName     string `json:"DeviceName"`
		RemoteEndPoint string `json:"RemoteEndPoint"`
		PlayState      *struct {
			PositionTicks int64  `json:"PositionTicks"`
			IsPaused      bool   `json:"IsPaused"`
			PlayMethod    string `json:"PlayMethod"`
		} `json:"PlayState"`
		NowPlayingItem *dto `json:"NowPlayingItem"`
	}
	if err := c.get(ctx, "/Sessions", "", true, &out); err != nil {
		return nil, err
	}
	var res []Session
	for _, s := range out {
		if s.NowPlayingItem == nil {
			continue
		}
		ss := Session{
			ID: s.ID, UserName: s.UserName, Client: s.Client, DeviceName: s.DeviceName,
			Local:        isLocal(s.RemoteEndPoint),
			RunTimeTicks: s.NowPlayingItem.RunTimeTicks,
			Item:         s.NowPlayingItem.item(),
		}
		if p := s.PlayState; p != nil {
			ss.Paused, ss.PositionTicks, ss.PlayMethod = p.IsPaused, p.PositionTicks, p.PlayMethod
		}
		res = append(res, ss)
	}
	return res, nil
}

// isLocal reports whether a session's remote address is on a private,
// loopback or link-local network.
func isLocal(endpoint string) bool {
	host := endpoint
	if h, _, err := net.SplitHostPort(endpoint); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if i := strings.IndexByte(host, '%'); i >= 0 {
		host = host[:i]
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast())
}

// maxPages bounds how far a windowed search pages into the library, and
// pageSize is its page size.
const (
	maxPages = 10
	pageSize = 100
)

type itemsResult struct {
	Items []dto `json:"Items"`
}

// pageWindow pages /Items newest first and keeps items whose time (at) is
// between from and to (a zero time is no bound), stopping once n are found,
// a page is wholly before the window, or maxPages is reached. The flag
// reports that the cap stopped the search. Items without a time are left
// out (counted as before the window: Jellyfin sorts them last). Without a
// window every item counts, so a page of n is enough.
func (c *Client) pageWindow(ctx context.Context, q url.Values, n int, from, to time.Time, at func(Item) time.Time) ([]Item, bool, error) {
	size := pageSize
	if from.IsZero() && to.IsZero() {
		size = max(1, min(n, pageSize))
	}
	var got []Item
	for page := range maxPages {
		q.Set("startIndex", strconv.Itoa(page*size))
		q.Set("limit", strconv.Itoa(size))
		var out itemsResult
		if err := c.get(ctx, "/Items", q.Encode(), true, &out); err != nil {
			return nil, false, err
		}
		older := 0
		for _, d := range out.Items {
			it := d.item()
			t := at(it)
			switch {
			case t.IsZero(), !from.IsZero() && t.Before(from):
				older++
			case !to.IsZero() && t.After(to):
			default:
				got = append(got, it)
			}
		}
		if len(got) >= n || len(out.Items) < size || older == len(out.Items) {
			return got[:min(len(got), n)], false, nil
		}
	}
	return got[:min(len(got), n)], true, nil
}

// History lists the n most recent plays by a user, played between from and
// to (a zero time is no bound). Jellyfin keeps only the last play of each
// item and cannot filter by play date, so the window is applied here.
func (c *Client) History(ctx context.Context, userID string, n int, from, to time.Time) ([]Item, bool, error) {
	q := url.Values{
		"userId": {userID}, "isPlayed": {"true"},
		"sortBy": {"DatePlayed"}, "sortOrder": {"Descending"},
		"recursive": {"true"}, "includeItemTypes": {"Movie,Episode,Audio"},
		"enableUserData": {"true"}, "fields": {"DateCreated"},
	}
	return c.pageWindow(ctx, q, n, from, to, func(i Item) time.Time { return i.PlayedAt })
}

// Recent lists the n newest items added to the library between from and to
// (a zero time is no bound). Without a window episodes are grouped into
// their season or series (ChildCount new episodes, AddedAt the newest
// one's); with one, items are listed individually.
func (c *Client) Recent(ctx context.Context, userID string, n int, from, to time.Time) ([]Item, bool, error) {
	if from.IsZero() && to.IsZero() {
		q := url.Values{
			"userId": {userID}, "groupItems": {"true"},
			"limit": {strconv.Itoa(n)}, "fields": {"DateCreated,DateLastMediaAdded"},
		}
		var out []dto
		if err := c.get(ctx, "/Items/Latest", q.Encode(), true, &out); err != nil {
			return nil, false, err
		}
		items := make([]Item, 0, len(out))
		for _, d := range out {
			items = append(items, d.item())
		}
		return items[:min(len(items), n)], false, nil
	}
	q := url.Values{
		"userId": {userID}, "sortBy": {"DateCreated"}, "sortOrder": {"Descending"},
		"recursive": {"true"}, "includeItemTypes": {"Movie,Episode,MusicAlbum"},
		"fields": {"DateCreated"},
	}
	return c.pageWindow(ctx, q, n, from, to, func(i Item) time.Time { return i.AddedAt })
}

// Photo fetches the primary image of an item, scaled to at most width.
func (c *Client) Photo(ctx context.Context, itemID string, width int) ([]byte, string, error) {
	q := url.Values{"maxWidth": {strconv.Itoa(width)}}
	res, err := c.request(ctx, "/Items/"+url.PathEscape(itemID)+"/Images/Primary", q.Encode(), true)
	if err != nil {
		return nil, "", err
	}
	defer netx.Drain(res)
	b, ct, err := netx.ReadImage(res, MaxPhoto)
	switch {
	case errors.Is(err, netx.ErrNotImage):
		return nil, "", ErrNotImage
	case err != nil:
		return nil, "", fmt.Errorf("jellyfin: %w", netx.StripURL(err))
	}
	return b, ct, nil
}
