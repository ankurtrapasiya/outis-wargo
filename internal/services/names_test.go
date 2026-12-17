// SPDX-License-Identifier: AGPL-3.0-only

package services

import (
	"strings"
	"testing"
)

func TestCheckUnit(t *testing.T) {
	for in, want := range map[string]string{
		"nginx":             "nginx.service",
		"backup.timer":      "backup.timer",
		"docker.socket":     "docker.socket",
		"user@1000.service": "user@1000.service",
		`systemd-fsck@dev-disk-by\x2duuid-1.service`: `systemd-fsck@dev-disk-by\x2duuid-1.service`,
	} {
		if got, err := CheckUnit(in); err != nil || got != want {
			t.Errorf("CheckUnit(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "../etc", "a;b", "a b", "x.scope", "user.slice", "dev-sda.device",
		"-H.service", "gui/501/x", "a=b.service", "a+b.service", `a\x2.service`, strings.Repeat("a", 300),
		".", "..", ".hidden.service", strings.Repeat(`\x2d`, 70) + ".service"} {
		if got, err := CheckUnit(in); err == nil {
			t.Errorf("CheckUnit(%q) = %q, want an error", in, got)
		}
	}
}

func TestCheckLabel(t *testing.T) {
	for _, in := range []string{"homebrew.mxcl.postgresql@16", "application.com.google.Chrome.89306222.205189742"} {
		if got, err := CheckLabel(in); err != nil || got != in {
			t.Errorf("CheckLabel(%q) = %q, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "gui/501/x", "a b", "-x", ".x", "a;b", strings.Repeat("a", 256)} {
		if _, err := CheckLabel(in); err == nil {
			t.Errorf("CheckLabel(%q) accepted", in)
		}
	}
}

// Linux numbers, not the test machine's: SIGUSR1 is 30 on macOS.
func TestLinuxSignal(t *testing.T) {
	for n, want := range map[int]string{10: "SIGUSR1", 64: "signal 64"} {
		if got := linuxSignal(n); got != want {
			t.Errorf("linuxSignal(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestSafeName(t *testing.T) {
	if !SafeName("nginx") || !SafeName("homebrew.mxcl.redis") || SafeName("a;b") || SafeName("gui/501/x") {
		t.Fatal("SafeName")
	}
}
