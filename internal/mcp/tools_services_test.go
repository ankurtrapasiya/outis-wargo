// SPDX-License-Identifier: AGPL-3.0-only

package mcp

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/kushalpandya/wargo/internal/httpx"
	"github.com/kushalpandya/wargo/internal/services"
)

func TestServicesListCapped(t *testing.T) {
	h := newReadHarness(t)
	var list services.ListResult
	for i := range 350 {
		list.Services = append(list.Services, services.Service{Name: fmt.Sprintf("u%d.service", i), Scope: "system", Kind: "service", State: "failed"})
	}
	list.Notes = []string{"User services are not shown: no admin account."}
	h.serve("GET /api/system/services", list)
	var out struct {
		Services []struct{ Name, State string }
		Total    int
		Notes    []string
	}
	h.call(t, "services_list", map[string]any{"failed": true}, &out)
	if len(out.Services) != 300 || out.Total != 350 || out.Services[0].Name != "u0.service" || len(out.Notes) != 1 {
		t.Fatalf("%d %d %v", len(out.Services), out.Total, out.Notes)
	}
}

func TestServicesListQuery(t *testing.T) {
	h := newReadHarness(t)
	var query string
	h.api.HandleFunc("GET /api/system/services", func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		httpx.OK(w, services.ListResult{})
	})
	var out map[string]any
	h.call(t, "services_list", map[string]any{"scope": "user", "failed": true, "all": true}, &out)
	if query != "all=1&failed=1&scope=user" {
		t.Fatal(query)
	}
}

func TestServicesListUntrusted(t *testing.T) {
	h := newReadHarness(t)
	h.serve("GET /api/system/services", services.ListResult{Services: []services.Service{
		{Name: "a.service", Description: strings.Repeat("x", 5000)},
		{Name: "run-u1.service", Description: "/usr/bin/cloudflared tunnel run --token eyJhIjoiYiJ9.sig"},
	}})
	var out struct {
		Services []struct{ Description string }
	}
	h.call(t, "services_list", nil, &out)
	if len(out.Services[0].Description) >= 5000 || strings.Contains(out.Services[1].Description, "eyJ") {
		t.Fatalf("%+v", out)
	}
}

func TestServiceStatusScopeFallback(t *testing.T) {
	h := newReadHarness(t)
	h.api.HandleFunc("GET /api/system/services/{scope}/{name}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("scope") == "system" {
			httpx.Fail(w, r, httpx.Errorf(http.StatusNotFound, "not_found", "No such service."))
			return
		}
		httpx.OK(w, services.Service{Name: "sync.service", Scope: "user", State: "failed", Result: "exit-code"})
	})
	var out struct{ Name, Scope, State, Result string }
	h.call(t, "service_status", map[string]any{"name": "sync"}, &out)
	if out.Scope != "user" || out.Name != "sync.service" || out.Result != "exit-code" {
		t.Fatalf("%+v", out)
	}
	h.fails(t, "service_status", map[string]any{"name": "sync", "scope": "system"}, "not_found")
}

func TestServiceLogRedactedAndAudited(t *testing.T) {
	h := newReadHarness(t)
	var lines string
	h.api.HandleFunc("GET /api/system/services/{scope}/{name}/log", func(w http.ResponseWriter, r *http.Request) {
		lines = r.URL.Query().Get("lines")
		httpx.OK(w, services.LogResult{Name: "backup.service", Scope: "system", Source: "journal", Hidden: 2,
			Note:  "2 lines hidden: login and authentication records",
			Lines: []services.LogLine{{Level: "err", Text: "auth failed WARGO_TOKEN=wargo_AAAAAAAAAAAAAAAAAAAAAAAA"}}})
	})
	var out struct {
		Name, Note string
		Hidden     int
		Lines      []struct{ Level, Text string }
	}
	h.call(t, "service_log", map[string]any{"name": "backup", "scope": "system", "lines": 900}, &out)
	if lines != "500" || out.Hidden != 2 || !strings.Contains(out.Note, "login and authentication") ||
		strings.Contains(out.Lines[0].Text, "wargo_AAAA") || out.Lines[0].Level != "err" {
		t.Fatalf("%s %+v", lines, out)
	}
	var target string
	if err := h.s.st.DB.QueryRow(`SELECT target FROM audit_log WHERE action = 'mcp.read' AND tool = 'service_log'`).Scan(&target); err != nil ||
		target != "service_log system/backup.service" {
		t.Fatal(target, err)
	}
}

func TestServiceLogBadNameNotAuditedRaw(t *testing.T) {
	h := newReadHarness(t)
	h.api.HandleFunc("GET /api/system/services/{scope}/{name}/log", func(w http.ResponseWriter, r *http.Request) {
		httpx.Fail(w, r, httpx.BadRequest("not a valid unit name"))
	})
	h.fails(t, "service_log", map[string]any{"name": "a;b", "scope": "system"}, "invalid_argument")
	var target string
	h.s.st.DB.QueryRow(`SELECT target FROM audit_log WHERE action = 'mcp.read' AND tool = 'service_log'`).Scan(&target)
	if target != "service_log" {
		t.Fatal(target)
	}
}

// "." and ".." would make an unroutable path; they are refused up front.
func TestServiceNameRefusedUpFront(t *testing.T) {
	h := newReadHarness(t)
	for _, name := range []string{".", "..", "a;b", ""} {
		h.fails(t, "service_status", map[string]any{"name": name}, "invalid_argument")
	}
}

func TestServicesHiddenWhereUnavailable(t *testing.T) {
	s, _ := endpointService(t, nil, nil)
	enable(t, s, NetworkLocal)
	api := http.NewServeMux()
	s.SetAPI(api)
	serveCaps(api).set("services", false)
	_, token := newAgent(t, s, LevelRead)
	names := toolNames(t, session(t, s, token))
	for _, n := range []string{"services_list", "service_status", "service_log"} {
		if slices.Contains(names, n) {
			t.Fatalf("%s listed: %v", n, names)
		}
	}
}
