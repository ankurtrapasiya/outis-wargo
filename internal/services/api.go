// SPDX-License-Identifier: AGPL-3.0-only

package services

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/kushalpandya/wargo/internal/httpx"
)

// cacheTTL keeps an agent stepping through failed units from running
// systemctl or launchctl for every call.
const cacheTTL = 5 * time.Second

// API serves the host's services on the private API.
type API struct {
	b   Backend
	now func() time.Time

	mu    sync.Mutex
	cache map[string]cached
}

type cached struct {
	at time.Time
	v  any
}

func New(b Backend) *API {
	return &API{b: b, now: time.Now, cache: map[string]cached{}}
}

func (s *API) Capabilities(ctx context.Context) (string, any) {
	ok, note := s.b.Available(ctx)
	v := map[string]any{"supported": true, "available": ok, "backend": s.b.Kind()}
	if note != "" {
		v["note"] = note
	}
	return "services", v
}

func (s *API) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/system/services", s.handle(func(r *http.Request) (any, error) {
		q := r.URL.Query()
		scope := Scope(q.Get("scope"))
		if scope == "all" {
			scope = ""
		}
		if scope != "" && scope != ScopeSystem && scope != ScopeUser {
			return nil, httpx.BadRequest("scope must be system, user or all")
		}
		return s.b.List(r.Context(), scope, q.Get("failed") == "1", q.Get("all") == "1")
	}))
	mux.HandleFunc("GET /api/system/services/{scope}/{name}", s.handle(func(r *http.Request) (any, error) {
		scope, name, err := s.target(r)
		if err != nil {
			return nil, err
		}
		return s.b.Status(r.Context(), scope, name)
	}))
	mux.HandleFunc("GET /api/system/services/{scope}/{name}/log", s.handle(func(r *http.Request) (any, error) {
		scope, name, err := s.target(r)
		if err != nil {
			return nil, err
		}
		lines := httpx.QueryInt(r, "lines", 100)
		if lines <= 0 {
			lines = 100
		}
		return s.b.Log(r.Context(), scope, name, min(lines, 500))
	}))
}

// target is the scope and canonical name in the request path.
func (s *API) target(r *http.Request) (Scope, string, error) {
	scope := Scope(r.PathValue("scope"))
	if scope != ScopeSystem && scope != ScopeUser {
		return "", "", httpx.BadRequest("scope must be system or user")
	}
	name, err := s.b.CheckName(r.PathValue("name"))
	if err != nil {
		return "", "", httpx.BadRequest(err.Error())
	}
	return scope, name, nil
}

// handle answers with fn's result, cached briefly per request URL.
func (s *API) handle(fn func(r *http.Request) (any, error)) http.HandlerFunc {
	return httpx.Handler(func(w http.ResponseWriter, r *http.Request) error {
		key := r.URL.RequestURI()
		s.mu.Lock()
		c, ok := s.cache[key]
		s.mu.Unlock()
		if ok && s.now().Sub(c.at) < cacheTTL {
			httpx.OK(w, c.v)
			return nil
		}
		v, err := fn(r)
		if errors.Is(err, ErrNotFound) {
			return httpx.Errorf(http.StatusNotFound, "not_found", "No such service.")
		}
		if err != nil {
			return err
		}
		s.mu.Lock()
		for k, old := range s.cache { // keep the map small
			if s.now().Sub(old.at) >= cacheTTL {
				delete(s.cache, k)
			}
		}
		s.cache[key] = cached{at: s.now(), v: v}
		s.mu.Unlock()
		httpx.OK(w, v)
		return nil
	})
}
