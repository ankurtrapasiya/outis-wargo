// SPDX-License-Identifier: AGPL-3.0-only

package integrations

import (
	"context"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/kushalpandya/wargo/internal/httpx"
)

// mediaSettings are a media server's saved settings (Plex's token or
// Jellyfin's API key in TokenSealed).
type mediaSettings struct {
	URL         string `json:"url"`
	TokenSealed string `json:"tokenSealed,omitempty"`
	Disabled    bool   `json:"disabled,omitempty"`
}

func (m mediaSettings) configured() bool { return m.URL != "" && m.TokenSealed != "" }

// key changes whenever the server or its secret does.
func (m mediaSettings) key() string { return m.URL + "\x00" + m.TokenSealed }

// mediaServer describes a media server integration: what its settings,
// status and messages share between Plex and Jellyfin.
type mediaServer struct {
	// id names it in routes, audit actions and logs; name is the display
	// name, secret what its secret is called ("token", "API key").
	id, name, storeKey, secret string
	secretRe                   *regexp.Regexp
	field                      func(*Service) *mediaSettings
	health                     func(*Service) *health
	// check returns the version at url, verifying secret.
	check     func(ctx context.Context, url, secret string) (string, error)
	errString func(error) string
}

// mediaInput is the body of a media server's settings PUT and test.
type mediaInput struct {
	URL   string  `json:"url"`
	Token *string `json:"token"`
}

func (in mediaInput) secret() string {
	if in.Token == nil {
		return ""
	}
	return strings.TrimSpace(*in.Token)
}

// effectiveMedia are ms's settings in effect: none while switched off.
func (s *Service) effectiveMedia(ms *mediaServer) mediaSettings {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st := *ms.field(s); !st.Disabled {
		return st
	}
	return mediaSettings{}
}

// savedMedia are ms's saved settings, switched off or not.
func (s *Service) savedMedia(ms *mediaServer) mediaSettings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return *ms.field(s)
}

// seedMedia loads ms's settings, seeding them from the config file (rawURL,
// secret, named cfgKey in warnings) when the store has none yet.
func (s *Service) seedMedia(ctx context.Context, ms *mediaServer, rawURL, secret, cfgKey string) {
	st := ms.field(s)
	ok, err := s.st.Get(ctx, ms.storeKey, st)
	if err != nil {
		slog.Warn("integrations: load "+ms.id+" settings", "err", err)
		return
	}
	if ok || rawURL == "" {
		return
	}
	u, err := normalizeURL(rawURL, "")
	if err != nil {
		return
	}
	st.URL = u
	if sec := strings.TrimSpace(secret); ms.secretRe.MatchString(sec) {
		st.TokenSealed, _ = s.st.Seal(sec)
	} else if sec != "" {
		slog.Warn("integrations: integrations." + ms.id + "." + cfgKey + " does not look like a " + ms.name + " " + ms.secret + "; ignored")
	}
	_ = s.st.Set(ctx, ms.storeKey, *st)
}

// mediaSecret unseals the secret of settings st.
func (s *Service) mediaSecret(ms *mediaServer, st mediaSettings) (string, error) {
	if !st.configured() {
		return "", httpx.Errorf(http.StatusConflict, "not_configured", ms.name+" is not configured")
	}
	sec, err := s.st.Unseal(st.TokenSealed)
	if err != nil || sec == "" {
		slog.Warn(ms.id+": can't decrypt the saved "+ms.secret, "err", err)
		return "", httpx.Errorf(http.StatusConflict, "not_configured", "Couldn't decrypt the saved "+ms.name+" "+ms.secret+"; enter it again")
	}
	return sec, nil
}

func (s *Service) mediaHealth(ctx context.Context, ms *mediaServer, force bool) *health {
	h := ms.health(s)
	h.mu.Lock()
	defer h.mu.Unlock()
	st := s.effectiveMedia(ms)
	if !force && h.configKey == st.key() && s.now().Sub(h.at) < healthTTL {
		return h
	}
	h.configKey, h.at = st.key(), s.now()
	h.ok, h.version, h.err = false, "", ""
	sec, err := s.mediaSecret(ms, st)
	if err != nil {
		h.err = err.Error()
		return h
	}
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	v, err := ms.check(cctx, st.URL, sec)
	h.version = v
	if err != nil {
		h.err = ms.errString(err)
		return h
	}
	h.ok = true
	return h
}

// MediaServerStatus is the browser-safe view of a media server integration
// (HasToken: its token or API key is saved).
type MediaServerStatus struct {
	URL        string `json:"url"`
	HasToken   bool   `json:"hasToken"`
	Configured bool   `json:"configured"`
	Enabled    bool   `json:"enabled"`
	Available  bool   `json:"available"`
	Version    string `json:"version,omitempty"`
	Error      string `json:"error,omitempty"`
}

func (s *Service) mediaStatus(ctx context.Context, ms *mediaServer, force bool) MediaServerStatus {
	st := s.savedMedia(ms)
	out := MediaServerStatus{URL: st.URL, HasToken: st.TokenSealed != "", Configured: st.configured(), Enabled: !st.Disabled}
	if !out.Configured || !out.Enabled {
		return out
	}
	h := s.mediaHealth(ctx, ms, force)
	h.mu.Lock()
	defer h.mu.Unlock()
	out.Available, out.Version, out.Error = h.ok, h.version, h.err
	return out
}

func (s *Service) mediaCapabilities(ctx context.Context, ms *mediaServer) (string, any) {
	st := s.mediaStatus(ctx, ms, false)
	return ms.id, map[string]any{"available": st.Available, "configured": st.Configured && st.Enabled, "version": st.Version, "error": st.Error}
}

// handlePutMedia saves ms's URL and, when given, its secret.
func (s *Service) handlePutMedia(ms *mediaServer) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		var in mediaInput
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		u, err := normalizeURL(in.URL, "")
		if err != nil {
			return err
		}
		sec := in.secret()
		if sec != "" && !ms.secretRe.MatchString(sec) {
			return httpx.BadRequest("That does not look like a " + ms.name + " " + ms.secret)
		}
		s.mu.Lock()
		cur := ms.field(s)
		next := mediaSettings{URL: u, TokenSealed: keepSecret(cur.URL, u, cur.TokenSealed), Disabled: keepDisabled(cur.Disabled, u)}
		if sec != "" {
			if next.TokenSealed, err = s.st.Seal(sec); err != nil {
				s.mu.Unlock()
				return err
			}
		}
		err = s.save(r.Context(), ms.storeKey, u, next)
		if err == nil {
			*cur = next
		}
		s.mu.Unlock()
		s.audit.Record(r, "integrations."+ms.id+".update", u, err, map[string]any{"tokenChanged": sec != ""})
		if err != nil {
			return err
		}
		httpx.OK(w, s.mediaStatus(r.Context(), ms, true))
		return nil
	}
}

// testMedia checks the given (else the saved) URL and secret of ms.
func (s *Service) testMedia(ctx context.Context, ms *mediaServer, w http.ResponseWriter, r *http.Request) error {
	var in mediaInput
	if r.ContentLength != 0 {
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
	}
	saved := s.savedMedia(ms)
	u := saved.URL
	if in.URL != "" {
		var err error
		if u, err = normalizeURL(in.URL, ""); err != nil {
			return err
		}
	}
	sec := in.secret()
	if sec == "" {
		var ok bool
		if sec, ok = s.savedSecret(saved.URL, u, saved.TokenSealed); !ok {
			return httpx.BadRequest("Enter the " + ms.secret + " to test a different address")
		}
	}
	if u == "" || sec == "" {
		return httpx.BadRequest("URL and " + ms.secret + " are required")
	}
	v, err := ms.check(ctx, u, sec)
	res := TestResult{OK: err == nil, Version: v, URL: u}
	if err != nil {
		res.Error = ms.errString(err)
	}
	httpx.OK(w, res)
	return nil
}

// mediaServerByID finds a media server integration by id; nil when unknown.
func mediaServerByID(id string) *mediaServer {
	for _, ms := range []*mediaServer{plexMedia, jellyfinMedia} {
		if ms.id == id {
			return ms
		}
	}
	return nil
}
