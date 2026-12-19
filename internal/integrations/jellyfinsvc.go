// SPDX-License-Identifier: AGPL-3.0-only

package integrations

import (
	"context"
	"errors"
	"net/http"
	"regexp"

	"github.com/kushalpandya/wargo/internal/httpx"
	"github.com/kushalpandya/wargo/internal/integrations/jellyfin"
)

// jellyfinKeyRe accepts Jellyfin API keys (32 hex characters) generously.
var jellyfinKeyRe = regexp.MustCompile(`^[A-Za-z0-9]{16,128}$`)

// jellyfinMedia takes the API key as token, like Plex's settings, so both
// cards send the same shape.
var jellyfinMedia = &mediaServer{
	id: "jellyfin", name: "Jellyfin", storeKey: keyJellyfin, secret: "API key", secretRe: jellyfinKeyRe,
	field:  func(s *Service) *mediaSettings { return &s.jf },
	health: func(s *Service) *health { return &s.jfHealth },
	check: func(ctx context.Context, url, key string) (string, error) {
		return jellyfin.New(url, key).Check(ctx)
	},
	errString: jellyfinErrString,
}

func (s *Service) jellyfinClient(st mediaSettings) (*jellyfin.Client, error) {
	key, err := s.mediaSecret(jellyfinMedia, st)
	if err != nil {
		return nil, err
	}
	return jellyfin.New(st.URL, key), nil
}

func jellyfinErrString(err error) string {
	switch {
	case errors.Is(err, jellyfin.ErrUnauthorized):
		return "Jellyfin rejected the API key"
	case errors.Is(err, jellyfin.ErrNotJellyfin):
		return "That server is not Jellyfin"
	}
	return errString(err)
}

// JellyfinFeature exposes /api/integrations/jellyfin. Activity and posters
// are served by MediaFeature.
type JellyfinFeature struct{ *Service }

func (s *Service) Jellyfin() *JellyfinFeature { return &JellyfinFeature{s} }

func (f *JellyfinFeature) Capabilities(ctx context.Context) (string, any) {
	return f.mediaCapabilities(ctx, jellyfinMedia)
}

func (f *JellyfinFeature) Register(mux *http.ServeMux) {
	mux.HandleFunc("PUT /api/integrations/jellyfin", httpx.Handler(f.handlePutMedia(jellyfinMedia)))
}
