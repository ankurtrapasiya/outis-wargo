// SPDX-License-Identifier: AGPL-3.0-only

package services

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeRun answers commands by the first matching argv prefix and records
// every call.
type fakeRun struct {
	answers []fakeAnswer
	calls   [][]string
	envs    [][]string
	asUser  []bool
}

type fakeAnswer struct {
	prefix         string
	stdout, stderr string
	err            error
	respond        func(argv []string) string // replaces stdout when set
}

func (f *fakeRun) on(prefix, stdout string) *fakeRun {
	f.answers = append(f.answers, fakeAnswer{prefix: prefix, stdout: stdout})
	return f
}

func (f *fakeRun) fail(prefix, stderr string) *fakeRun {
	f.answers = append(f.answers, fakeAnswer{prefix: prefix, stderr: stderr, err: errors.New("exit status 1")})
	return f
}

func (f *fakeRun) run(_ context.Context, asUser bool, env []string, argv ...string) ([]byte, []byte, error) {
	f.calls = append(f.calls, argv)
	f.envs = append(f.envs, env)
	f.asUser = append(f.asUser, asUser)
	cmd := strings.Join(argv, " ")
	for _, a := range f.answers {
		if strings.HasPrefix(cmd, a.prefix) {
			if a.respond != nil {
				return []byte(a.respond(argv)), nil, nil
			}
			return []byte(a.stdout), []byte(a.stderr), a.err
		}
	}
	return nil, []byte("unexpected command"), fmt.Errorf("unexpected command %q", cmd)
}

func (f *fakeRun) called(prefix string) int {
	n := 0
	for _, c := range f.calls {
		if strings.HasPrefix(strings.Join(c, " "), prefix) {
			n++
		}
	}
	return n
}

func newTestSystemd(f *fakeRun) *systemd {
	return &systemd{run: f.run, adminUID: func() int { return 1000 }, adminName: func() string { return "tester" },
		journalLimited: func() bool { return false }, booted: func() bool { return true }}
}

const listArgv = "systemctl list-units --all --plain --no-legend --no-pager --type=service,timer,socket"

func TestSystemdListArgv(t *testing.T) {
	var rows strings.Builder
	for i := range 250 {
		fmt.Fprintf(&rows, "u%d.service loaded active running U%d\n", i, i)
	}
	f := (&fakeRun{}).on(listArgv, rows.String())
	f.answers = append(f.answers, fakeAnswer{prefix: "systemctl show -p " + showProps + " -- ", respond: func(argv []string) string {
		var show strings.Builder
		for _, u := range argv[5:] {
			fmt.Fprintf(&show, "Id=%s\nLoadState=loaded\nActiveState=active\n\n", u)
		}
		return show.String()
	}})
	res, err := newTestSystemd(f).List(t.Context(), ScopeSystem, true, false)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.calls[0], strings.Fields(listArgv+" --state=failed")) || f.called("systemctl show") != 3 {
		t.Fatalf("%q", f.calls)
	}
	if len(f.calls[1]) != 5+100 || f.calls[1][4] != "--" {
		t.Fatalf("chunk %q", f.calls[1][:5])
	}
	if !slices.Contains(f.envs[0], "LC_ALL=C") || !slices.Contains(f.envs[0], "TZ=UTC") || f.asUser[0] {
		t.Fatalf("env %q user %v", f.envs[0], f.asUser[0])
	}
	if len(res.Services) != 250 {
		t.Fatalf("%d services", len(res.Services))
	}
}

func TestSystemdListUserManagerDown(t *testing.T) {
	f := (&fakeRun{}).
		fail("systemctl --user", "Failed to connect to bus: No medium found").
		on(listArgv, "a.service loaded failed failed A\n").
		on("systemctl show", "Id=a.service\nLoadState=loaded\nActiveState=failed\n")
	res, err := newTestSystemd(f).List(t.Context(), "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Services) != 1 || res.Services[0].Scope != ScopeSystem || len(res.Notes) != 1 || !strings.Contains(res.Notes[0], "User services") {
		t.Fatalf("%+v", res)
	}
	if !f.asUser[slices.IndexFunc(f.calls, func(c []string) bool { return c[1] == "--user" })] {
		t.Fatal("user scope did not run as the admin")
	}
}

func TestSystemdListNoAdmin(t *testing.T) {
	f := (&fakeRun{}).on(listArgv, "")
	s := newTestSystemd(f)
	s.adminUID = func() int { return -1 }
	res, err := s.List(t.Context(), "", false, false)
	if err != nil || len(res.Notes) != 1 || f.called("systemctl --user") != 0 {
		t.Fatalf("%+v %v %q", res, err, f.calls)
	}
}

func TestSystemdStatusTimerTriggered(t *testing.T) {
	f := (&fakeRun{}).
		on("systemctl show -p "+showProps+","+timerProps+" -- backup.timer",
			"Id=backup.timer\nLoadState=loaded\nActiveState=active\nUnit=backup.service\nTimersCalendar={ OnCalendar=daily ; next_elapse=n/a }\n").
		on("systemctl show -p "+showProps+" -- backup.service",
			"Id=backup.service\nLoadState=loaded\nActiveState=failed\nResult=exit-code\nExecMainCode=1\nExecMainStatus=2\n")
	s, err := newTestSystemd(f).Status(t.Context(), ScopeSystem, "backup.timer")
	if err != nil {
		t.Fatal(err)
	}
	if s.Timer == nil || s.Timer.TriggeredResult != "exit-code" || s.Timer.TriggeredExit == nil || *s.Timer.TriggeredExit.Code != 2 {
		t.Fatalf("%+v %+v", s, s.Timer)
	}
}

func TestSystemdStatusNotFound(t *testing.T) {
	f := (&fakeRun{}).on("systemctl show", "Id=nope.service\nLoadState=not-found\n")
	if _, err := newTestSystemd(f).Status(t.Context(), ScopeSystem, "nope.service"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

const journalArgv = "journalctl --no-pager --quiet --output=json --output-fields=MESSAGE,PRIORITY,SYSLOG_IDENTIFIER,SYSLOG_FACILITY --reverse"

func logFake(journal string) *fakeRun {
	return (&fakeRun{}).on("systemctl", "LoadState=loaded\n").on(journalArgv, journal)
}

func TestSystemdLogArgvSystem(t *testing.T) {
	f := logFake("")
	if _, err := newTestSystemd(f).Log(t.Context(), ScopeSystem, "nginx.service", 100); err != nil {
		t.Fatal(err)
	}
	last := f.calls[len(f.calls)-1]
	if strings.Join(last, " ") != journalArgv+" --lines=400 --unit=nginx.service" || f.asUser[len(f.calls)-1] {
		t.Fatalf("%q", last)
	}
}

func TestSystemdLogArgvUser(t *testing.T) {
	f := logFake("")
	if _, err := newTestSystemd(f).Log(t.Context(), ScopeUser, "sync.service", 500); err != nil {
		t.Fatal(err)
	}
	want := journalArgv + " --lines=2000 _SYSTEMD_USER_UNIT=sync.service _UID=1000 + USER_UNIT=sync.service _UID=1000"
	if got := strings.Join(f.calls[len(f.calls)-1], " "); got != want {
		t.Fatalf("%s", got)
	}
	if f.calls[0][1] != "--user" {
		t.Fatalf("existence check %q", f.calls[0])
	}
}

func TestSystemdLogNotFound(t *testing.T) {
	f := (&fakeRun{}).on("systemctl", "LoadState=not-found\n")
	if _, err := newTestSystemd(f).Log(t.Context(), ScopeSystem, "nope.service", 10); !errors.Is(err, ErrNotFound) || f.called("journalctl") != 0 {
		t.Fatal(err)
	}
}

// A log of nothing but login records: no lines, the hidden count, no error.
func TestSystemdLogAuthNote(t *testing.T) {
	f := logFake(journalLine("4", "6", "a", 3) + journalLine("10", "6", "b", 2) + journalLine("4", "6", "c", 1))
	res, err := newTestSystemd(f).Log(t.Context(), ScopeSystem, "ssh.service", 10)
	if err != nil || res.Note != "3 lines hidden: login and authentication records" || res.Hidden != 3 || len(res.Lines) != 0 || res.Source != SourceJournal {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestSystemdAvailable(t *testing.T) {
	d := newTestSystemd(&fakeRun{})
	if ok, _ := d.Available(t.Context()); !ok {
		t.Fatal("booted host reported unavailable")
	}
	d.booted = func() bool { return false }
	if ok, note := d.Available(t.Context()); ok || !strings.Contains(note, "systemd") {
		t.Fatal(ok, note)
	}
}

func TestHostRunnerTimeout(t *testing.T) {
	old := cmdTimeout
	cmdTimeout = 100 * time.Millisecond
	t.Cleanup(func() { cmdTimeout = old })
	start := time.Now()
	_, _, err := hostRunner(t.Context(), false, nil, "sleep", "5")
	if err == nil || !strings.Contains(err.Error(), "timed out") || time.Since(start) > 3*time.Second {
		t.Fatal(err, time.Since(start))
	}
}

func TestSystemdLogUnreadable(t *testing.T) {
	f := (&fakeRun{}).on("systemctl", "LoadState=loaded\n")
	f.answers = append(f.answers, fakeAnswer{prefix: journalArgv, stderr: "No journal files were opened due to insufficient permissions.\n", err: errors.New("exit status 1")})
	res, err := newTestSystemd(f).Log(t.Context(), ScopeSystem, "nginx.service", 10)
	if err != nil || len(res.Lines) != 0 || !strings.Contains(res.Note, "systemd-journal") {
		t.Fatalf("%+v %v", res, err)
	}
}

// journalctl reports nothing when it hides the system journal from an
// account outside the journal groups, so the note comes from the groups.
func TestSystemdLogLimitedAccount(t *testing.T) {
	d := newTestSystemd(logFake(""))
	d.journalLimited = func() bool { return true }
	res, err := d.Log(t.Context(), ScopeSystem, "nginx.service", 10)
	if err != nil || !strings.Contains(res.Note, "systemd-journal") {
		t.Fatalf("%+v %v", res, err)
	}
	res, _ = d.Log(t.Context(), ScopeUser, "sync.service", 10)
	if res.Note != "" {
		t.Fatalf("user scope: %q", res.Note)
	}
}
