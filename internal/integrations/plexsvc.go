// SPDX-License-Identifier: AGPL-3.0-only

package integrations

import (
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"

	"github.com/kushalpandya/wargo/internal/httpx"
	"github.com/kushalpandya/wargo/internal/integrations/plex"
)

var plexMedia = &mediaServer{
	id: "plex", name: "Plex", storeKey: keyPlex, secret: "token", secretRe: plexTokenRe,
	field:  func(s *Service) *mediaSettings { return &s.px },
	health: func(s *Service) *health { return &s.pxHealth },
	check: func(ctx context.Context, url, tok string) (string, error) {
		return plex.New(url, tok).Check(ctx)
	},
	errString: plexErrString,
}

func (s *Service) plexClient(st mediaSettings) (*plex.Client, error) {
	tok, err := s.mediaSecret(plexMedia, st)
	if err != nil {
		return nil, err
	}
	return plex.New(st.URL, tok), nil
}

func plexErrString(err error) string {
	if errors.Is(err, plex.ErrUnauthorized) {
		return "Plex rejected the token"
	}
	return errString(err)
}

// PlexFeature exposes /api/integrations/plex/*. Activity and posters are
// served by MediaFeature.
type PlexFeature struct{ *Service }

func (s *Service) Plex() *PlexFeature { return &PlexFeature{s} }

func (f *PlexFeature) Capabilities(ctx context.Context) (string, any) {
	return f.mediaCapabilities(ctx, plexMedia)
}

func (f *PlexFeature) Register(mux *http.ServeMux) {
	s := f.Service
	mux.HandleFunc("PUT /api/integrations/plex", httpx.Handler(s.handlePutMedia(plexMedia)))
	mux.HandleFunc("POST /api/integrations/plex/import-token", httpx.Handler(s.handleImportPlexToken))
}

// --- token import from Preferences.xml ---

var plexTokenRe = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)

// parsePlexSecret reads the token from Preferences.xml or, for the macOS
// app, its preferences plist.
func parsePlexSecret(rel string, r io.Reader) (string, error) {
	if !strings.HasSuffix(rel, ".plist") {
		return parsePlexToken(r)
	}
	m, err := decodePrefs(r)
	if err != nil {
		return "", errors.New("The Plex preferences file could not be read")
	}
	t, _ := m["PlexOnlineToken"].(string)
	return checkPlexToken(t, "The Plex preferences file")
}

// parsePlexToken extracts PlexOnlineToken from a Preferences.xml.
func parsePlexToken(r io.Reader) (string, error) {
	var prefs struct {
		XMLName xml.Name `xml:"Preferences"`
		Token   string   `xml:"PlexOnlineToken,attr"`
	}
	if err := xml.NewDecoder(r).Decode(&prefs); err != nil {
		return "", errors.New("Preferences.xml could not be parsed")
	}
	return checkPlexToken(prefs.Token, "Preferences.xml")
}

// checkPlexToken validates a token read from file (named in errors).
func checkPlexToken(t, file string) (string, error) {
	switch t = strings.TrimSpace(t); {
	case t == "":
		return "", errors.New(file + " has no token (sign the server in to Plex first)")
	case !plexTokenRe.MatchString(t):
		return "", errors.New(file + " has no valid token")
	}
	return t, nil
}

func (s *Service) handleImportPlexToken(w http.ResponseWriter, r *http.Request) error {
	err := s.importSecret(r, secretImport{
		action: "integrations.plex.import_token", name: "Plex", what: "the token",
		notDetected: "That path is not the preferences file of a detected Plex install",
		candidates:  func(d *Discovery) []Candidate { return d.Plex },
		parse:       parsePlexSecret,
		savedURL:    func() string { return s.savedMedia(plexMedia).URL },
		apply: func(ctx context.Context, u, tok string) error {
			sealed, err := s.st.Seal(tok)
			if err != nil {
				return err
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			next := mediaSettings{URL: u, TokenSealed: sealed, Disabled: keepDisabled(s.px.Disabled, u)}
			if err := s.save(ctx, keyPlex, u, next); err != nil {
				return err
			}
			s.px = next
			return nil
		},
	})
	if err != nil {
		return err
	}
	httpx.OK(w, s.mediaStatus(r.Context(), plexMedia, true))
	return nil
}
