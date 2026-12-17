// SPDX-License-Identifier: AGPL-3.0-only

package services

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// fakeBackend records calls and answers from its fields.
type fakeBackend struct {
	calls     []string
	lastLines int
	lastQuery [3]any
	err       error
}

func (*fakeBackend) Kind() string                             { return "fake" }
func (*fakeBackend) Available(context.Context) (bool, string) { return true, "" }
func (*fakeBackend) CheckName(n string) (string, error)       { return CheckUnit(n) }

func (f *fakeBackend) List(_ context.Context, scope Scope, failed, all bool) (ListResult, error) {
	f.calls = append(f.calls, "list")
	f.lastQuery = [3]any{scope, failed, all}
	return ListResult{Services: []Service{}}, f.err
}

func (f *fakeBackend) Status(_ context.Context, scope Scope, name string) (Service, error) {
	f.calls = append(f.calls, "status "+string(scope)+"/"+name)
	return Service{Name: name, Scope: scope}, f.err
}

func (f *fakeBackend) Log(_ context.Context, scope Scope, name string, lines int) (LogResult, error) {
	f.calls = append(f.calls, "log "+string(scope)+"/"+name)
	f.lastLines = lines
	return LogResult{Name: name, Scope: scope}, f.err
}

type routeHarness struct {
	b   *fakeBackend
	s   *API
	mux *http.ServeMux
	now time.Time
}

func newRoutes() *routeHarness {
	h := &routeHarness{b: &fakeBackend{}, mux: http.NewServeMux(), now: time.Unix(1_800_000_000, 0)}
	h.s = New(h.b)
	h.s.now = func() time.Time { return h.now }
	h.s.Register(h.mux)
	return h
}

func (h *routeHarness) get(t *testing.T, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	return rec
}

func TestRoutesList(t *testing.T) {
	h := newRoutes()
	if rec := h.get(t, "/api/system/services?scope=user&failed=1&all=1"); rec.Code != 200 {
		t.Fatal(rec.Code, rec.Body)
	}
	if h.b.lastQuery != [3]any{ScopeUser, true, true} {
		t.Fatal(h.b.lastQuery)
	}
	h.get(t, "/api/system/services")
	if h.b.lastQuery != [3]any{Scope(""), false, false} {
		t.Fatal(h.b.lastQuery)
	}
	if rec := h.get(t, "/api/system/services?scope=root"); rec.Code != 400 {
		t.Fatal(rec.Code)
	}
}

func TestRoutesRejectBadNames(t *testing.T) {
	h := newRoutes()
	for _, target := range []string{
		"/api/system/services/system/..%2Fetc", "/api/system/services/system/a;b", "/api/system/services/root/x",
		"/api/system/services/system/x.scope", "/api/system/services/system/x.scope/log",
	} {
		if rec := h.get(t, target); rec.Code != 400 {
			t.Errorf("%s: %d", target, rec.Code)
		}
	}
	if len(h.b.calls) != 0 {
		t.Fatal(h.b.calls)
	}
}

func TestRoutesStatusCanonicalName(t *testing.T) {
	h := newRoutes()
	rec := h.get(t, "/api/system/services/system/nginx")
	var s Service
	json.Unmarshal(rec.Body.Bytes(), &s)
	if rec.Code != 200 || s.Name != "nginx.service" || h.b.calls[0] != "status system/nginx.service" {
		t.Fatal(rec.Code, s, h.b.calls)
	}
}

func TestRoutesNotFound(t *testing.T) {
	h := newRoutes()
	h.b.err = ErrNotFound
	if rec := h.get(t, "/api/system/services/user/x.service"); rec.Code != 404 {
		t.Fatal(rec.Code)
	}
	if rec := h.get(t, "/api/system/services/user/x.service/log"); rec.Code != 404 {
		t.Fatal(rec.Code)
	}
}

func TestRoutesLogLinesClamped(t *testing.T) {
	h := newRoutes()
	for q, want := range map[string]int{"": 100, "?lines=0": 100, "?lines=30": 30, "?lines=9999": 500} {
		h.get(t, "/api/system/services/system/x.service/log"+q)
		if h.b.lastLines != want {
			t.Errorf("%q: %d", q, h.b.lastLines)
		}
	}
}

func TestRoutesCache(t *testing.T) {
	h := newRoutes()
	h.get(t, "/api/system/services/system/x.service")
	h.get(t, "/api/system/services/system/x.service")
	if len(h.b.calls) != 1 {
		t.Fatal(h.b.calls)
	}
	h.now = h.now.Add(6 * time.Second)
	h.get(t, "/api/system/services/system/x.service")
	if len(h.b.calls) != 2 {
		t.Fatal(h.b.calls)
	}
}

func TestCapabilities(t *testing.T) {
	k, v := newRoutes().s.Capabilities(t.Context())
	m := v.(map[string]any)
	if k != "services" || m["available"] != true || m["supported"] != true || m["backend"] != "fake" {
		t.Fatal(k, m)
	}
}
