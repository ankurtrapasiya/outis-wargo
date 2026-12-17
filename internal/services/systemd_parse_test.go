// SPDX-License-Identifier: AGPL-3.0-only

package services

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// systemdVersions are the fixture directories, captured with
// testdata/capture-systemd.sh.
var systemdVersions = []string{"247", "252", "current"}

func fixture(t *testing.T, parts ...string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(append([]string{"testdata"}, parts...)...))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func eachSystemd(t *testing.T, fn func(t *testing.T, v string)) {
	for _, v := range systemdVersions {
		t.Run(v, func(t *testing.T) { fn(t, v) })
	}
}

func showOne(t *testing.T, b []byte) Service {
	t.Helper()
	recs := parseShow(b)
	if len(recs) != 1 {
		t.Fatalf("%d records", len(recs))
	}
	s, err := serviceFromShow(recs[0], ScopeSystem)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestParseListUnits(t *testing.T) {
	eachSystemd(t, func(t *testing.T, v string) {
		rows := parseListUnits(fixture(t, "systemd", v, "list-failed.txt"))
		want := listRow{Name: "wargo-fixture-fail.service", Load: "loaded", Active: "failed", Sub: "failed"}
		if !slices.Contains(rows, want) {
			t.Fatalf("%+v", rows)
		}
		if all := parseListUnits(fixture(t, "systemd", v, "list-units.txt")); len(all) < 10 {
			t.Fatalf("only %d units", len(all))
		}
	})
}

func TestParseListUnitsMarker(t *testing.T) {
	rows := parseListUnits([]byte("● auditd.service not-found inactive dead auditd.service\n"))
	if len(rows) != 1 || rows[0].Name != "auditd.service" || rows[0].Load != "not-found" {
		t.Fatalf("%+v", rows)
	}
}

func TestServiceFromShowFailed(t *testing.T) {
	eachSystemd(t, func(t *testing.T, v string) {
		s := showOne(t, fixture(t, "systemd", v, "show-failed.txt"))
		if s.Name != "wargo-fixture-fail.service" || s.Kind != "service" || s.State != StateFailed || s.Result != "exit-code" ||
			s.LastExit == nil || s.LastExit.Code == nil || *s.LastExit.Code != 1 || s.StoppedAt == nil || s.LogSource != SourceJournal {
			t.Fatalf("%+v", s)
		}
	})
}

func TestServiceFromShowSignal(t *testing.T) {
	eachSystemd(t, func(t *testing.T, v string) {
		s := showOne(t, fixture(t, "systemd", v, "show-signal.txt"))
		if s.Result != "signal" || s.LastExit == nil || s.LastExit.Signal != "SIGKILL" || s.LastExit.Code != nil || s.StartedAt == nil {
			t.Fatalf("%+v", s)
		}
	})
}

func TestServiceFromShowTimer(t *testing.T) {
	eachSystemd(t, func(t *testing.T, v string) {
		s := showOne(t, fixture(t, "systemd", v, "show-timer.txt"))
		if s.Kind != "timer" || s.State != StateWaiting || s.Timer == nil || !strings.Contains(s.Timer.Schedule, "03:00:00") ||
			s.Timer.NextRun == nil || s.Timer.LastRun != nil || s.Timer.Triggers != "wargo-fixture-timer.service" {
			t.Fatalf("%+v %+v", s, s.Timer)
		}
	})
}

func TestServiceFromShowNotFound(t *testing.T) {
	eachSystemd(t, func(t *testing.T, v string) {
		recs := parseShow(fixture(t, "systemd", v, "show-notfound.txt"))
		if _, err := serviceFromShow(recs[0], ScopeSystem); !errors.Is(err, ErrNotFound) {
			t.Fatal(err)
		}
	})
}

func TestParseShowRecords(t *testing.T) {
	eachSystemd(t, func(t *testing.T, v string) {
		if recs := parseShow(fixture(t, "systemd", v, "show-list.txt")); len(recs) != 3 || recs[2]["Id"] != "systemd-journald.service" {
			t.Fatalf("%v", recs)
		}
	})
}

// A unit's command line can carry a token (cloudflared tunnel run
// --token ...). Even if systemctl printed it, it must not reach the model.
func TestParseShowIgnoresUnrequested(t *testing.T) {
	rec := "Id=cloudflared.service\nLoadState=loaded\nActiveState=active\nSubState=running\n" +
		"ExecStart={ path=/usr/bin/cloudflared ; argv[]=cloudflared tunnel run --token eyJabc ; ignore_errors=no }\n" +
		"Environment=TOKEN=x\nMainPID=42\n"
	s := showOne(t, []byte(rec))
	b, _ := json.Marshal(s)
	if bytes.Contains(b, []byte("eyJabc")) || bytes.Contains(b, []byte("TOKEN")) || s.State != StateRunning || s.PID != 42 {
		t.Fatalf("%s", b)
	}
}

func TestParseShowUnknownKeys(t *testing.T) {
	s := showOne(t, []byte("Id=x.service\nLoadState=loaded\nActiveState=weird\nSomethingNew=1\nActiveEnterTimestamp=not a time\n"))
	if s.State != StateUnknown || s.StartedAt != nil {
		t.Fatalf("%+v", s)
	}
}

func TestParseSystemdTime(t *testing.T) {
	want := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	for in, ok := range map[string]bool{"Wed 2026-12-16 10:00:00 UTC": true, "1797415200000000": true, "n/a": false, "": false, "0": false} {
		got := parseSystemdTime(in)
		if ok != (got != nil) || (ok && !got.Equal(want)) {
			t.Errorf("parseSystemdTime(%q) = %v", in, got)
		}
	}
}

// journalLine is one line of journalctl JSON output.
func journalLine(facility, prio, msg string, us int) string {
	b, _ := json.Marshal(map[string]string{"SYSLOG_FACILITY": facility, "PRIORITY": prio, "MESSAGE": msg,
		"__REALTIME_TIMESTAMP": strconv.Itoa(us)})
	return string(b) + "\n"
}

func TestParseJournalLines(t *testing.T) {
	eachSystemd(t, func(t *testing.T, v string) {
		lines, hidden, _ := parseJournalLines(bytes.NewReader(fixture(t, "systemd", v, "journal.json")), 2, 8)
		// --reverse gives newest first; the newest two are returned oldest first.
		if hidden != 0 || len(lines) != 2 || !strings.HasPrefix(lines[1].Text, "Failed to start") ||
			lines[1].Level != "err" || lines[0].At == nil || lines[0].At.After(*lines[1].At) {
			t.Fatalf("%+v", lines)
		}
	})
}

func TestParseJournalTruncated(t *testing.T) {
	three := journalLine("3", "6", "c", 3) + journalLine("3", "6", "b", 2) + journalLine("3", "6", "a", 1)
	if _, _, cut := parseJournalLines(strings.NewReader(three), 2, 8); !cut {
		t.Error("older lines left out but not truncated")
	}
	if _, _, cut := parseJournalLines(strings.NewReader(three), 3, 12); cut {
		t.Error("all lines returned but truncated")
	}
	// The read limit was reached while dropping auth lines: older lines exist.
	auth := journalLine("4", "6", "x", 2) + journalLine("4", "6", "y", 1)
	if lines, _, cut := parseJournalLines(strings.NewReader(auth+journalLine("3", "6", "ok", 0)), 5, 3); !cut || len(lines) != 1 {
		t.Error("read limit reached but not truncated")
	}
}

func TestParseJournalLongLine(t *testing.T) {
	lines, _, _ := parseJournalLines(strings.NewReader(journalLine("3", "6", strings.Repeat("x", 100000), 1)), 1, 4)
	if len(lines[0].Text) > maxLine+len("…") || !strings.HasSuffix(lines[0].Text, "…") {
		t.Fatal(len(lines[0].Text))
	}
}

func TestParseJournalAuthDropped(t *testing.T) {
	in := journalLine("3", "6", "started", 3) + journalLine("4", "6", "Accepted publickey for kushal", 2) +
		journalLine("10", "5", "session opened", 1) + journalLine("3", "3", "failed", 0)
	lines, hidden, _ := parseJournalLines(strings.NewReader(in), 10, 40)
	if hidden != 2 || len(lines) != 2 || lines[0].Text != "failed" || lines[1].Text != "started" {
		t.Fatalf("%d %+v", hidden, lines)
	}
}
