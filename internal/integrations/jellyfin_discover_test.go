// SPDX-License-Identifier: AGPL-3.0-only

package integrations

import (
	"context"
	"net/http"
	"testing"
)

func TestIsJellyfinServer(t *testing.T) {
	for img, want := range map[string]bool{
		"jellyfin/jellyfin:latest": true, "lscr.io/linuxserver/jellyfin": true, "ghcr.io/hotio/jellyfin:release": true,
		"fallenbagel/jellyseerr": false, "cyfershepard/jellystat": false, "hrfee/jfa-go": false,
		"rafaelmartins/jellyfin-exporter": false, "luigi311/jellyplex-watched": false,
		"jellyfin/jellyfin-vue": false, "jellyfin/jellyfin-ffmpeg": false, "nginx": false,
	} {
		if isJellyfinServer(img) != want {
			t.Errorf("%s: want %v", img, want)
		}
	}
}

func TestDiscoverJellyfinDocker(t *testing.T) {
	cs := []dockerContainer{
		{ID: "j1", Names: []string{"/jellyfin"}, Image: "jellyfin/jellyfin", State: "running", Ports: []struct {
			IP          string `json:"IP"`
			PrivatePort int    `json:"PrivatePort"`
			PublicPort  int    `json:"PublicPort"`
			Type        string `json:"Type"`
		}{{"0.0.0.0", 8920, 8921, "tcp"}, {"0.0.0.0", 8096, 8097, "tcp"}},
			Mounts: []struct {
				Type        string `json:"Type"`
				Source      string `json:"Source"`
				Destination string `json:"Destination"`
			}{{"bind", t.TempDir(), "/config"}}},
		{ID: "j2", Names: []string{"/seerr"}, Image: "fallenbagel/jellyseerr", State: "running"},
		{ID: "j3", Names: []string{"/jf-host"}, Image: "lscr.io/linuxserver/jellyfin", State: "running"},
	}
	cs[2].HostConfig.NetworkMode = "host"
	_, _, _, jf := discover(cs)
	if len(jf) != 2 {
		t.Fatalf("candidates = %+v", jf)
	}
	// A config folder is never offered for import.
	if jf[0].URL != "http://127.0.0.1:8097" || jf[0].Source != "container" || jf[0].ConfigPath != "" || jf[0].ConfigReadable {
		t.Fatalf("mapped: %+v", jf[0])
	}
	if jf[1].URL != "http://127.0.0.1:8096" || jf[1].Note != "Assumes the default port 8096" {
		t.Fatalf("host network: %+v", jf[1])
	}
}

func jellyfinIdentity(product string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/System/Info/Public" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"Id":"abc123","Version":"10.10.3","ProductName":"` + product + `"}`))
	}
}

func TestDiscoverJellyfinNative(t *testing.T) {
	u, port := portOf(t, serve(t, jellyfinIdentity("Jellyfin Server")))
	_, _, _, jf := nativeCandidates(context.Background(), nil, "127.0.0.1", map[string]int{"jellyfin": port}, nil)
	if len(jf) != 1 || jf[0].URL != u || jf[0].Source != "native" || jf[0].State != "running" {
		t.Fatalf("candidates = %+v", jf)
	}
	// already found in a container: not repeated
	have := []Candidate{{Source: "container", URL: u}}
	if _, _, _, jf = nativeCandidates(context.Background(), nil, "127.0.0.1", map[string]int{"jellyfin": port}, have); len(jf) != 0 {
		t.Fatalf("container duplicate: %+v", jf)
	}
}
