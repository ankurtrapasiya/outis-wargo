// SPDX-License-Identifier: AGPL-3.0-only

package services

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func newTestLaunchd(f *fakeRun) *launchd {
	return &launchd{run: f.run, uid: func() int { return 501 }, now: func() time.Time { return fixtureNow },
		procStart: func(int) (time.Time, error) { return fixtureNow.Add(-time.Hour), nil }}
}

func TestLaunchdUserDomainFallback(t *testing.T) {
	f := (&fakeRun{}).fail("launchctl print gui/501", "Bad request.").
		on("launchctl print user/501", "\tservices = {\n\t\t0 1 dev.x\n\t}\n")
	res, err := newTestLaunchd(f).List(t.Context(), ScopeUser, false, false)
	if err != nil || len(res.Services) != 1 || res.Services[0].State != StateFailed {
		t.Fatalf("%+v %v %q", res, err, f.calls)
	}
}

func TestLaunchdUserScopeUnavailable(t *testing.T) {
	f := (&fakeRun{}).fail("launchctl print gui/501", "Bad request.").fail("launchctl print user/501", "Bad request.")
	res, err := newTestLaunchd(f).List(t.Context(), ScopeUser, false, false)
	if err != nil || len(res.Services) != 0 || len(res.Notes) != 1 {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestLaunchdLogLongLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.out")
	os.WriteFile(path, []byte(strings.Repeat("y", 50000)+"\n"), 0o600)
	print := fmt.Sprintf("gui/501/x = {\n\tstdout path = %s\n}\n", path)
	res, _ := newTestLaunchd((&fakeRun{}).on("launchctl print gui/501/x", print)).Log(t.Context(), ScopeUser, "x", 3)
	if len(res.Lines) != 1 || len(res.Lines[0].Text) > maxLine+len("…") {
		t.Fatalf("%+v", res.Lines)
	}
}

func TestLaunchdListHidesApple(t *testing.T) {
	domain := string(fixture(t, "launchd", macOSVersion, "domain-gui.txt"))
	f := (&fakeRun{}).on("launchctl print gui/501", domain)
	res, _ := newTestLaunchd(f).List(t.Context(), ScopeUser, false, false)
	all, _ := newTestLaunchd(f).List(t.Context(), ScopeUser, false, true)
	for _, s := range res.Services {
		if hiddenLabel(s.Name) {
			t.Fatalf("%s listed", s.Name)
		}
	}
	if len(res.Services) != 4 || len(all.Services) != 7 {
		t.Fatalf("%d %d", len(res.Services), len(all.Services))
	}
	failed, _ := newTestLaunchd(f).List(t.Context(), ScopeUser, true, false)
	if len(failed.Services) != 2 || failed.Services[1].LastExit.Signal != "SIGKILL" {
		t.Fatalf("%+v", failed.Services)
	}
}

func TestLaunchdStatusRunningStart(t *testing.T) {
	f := (&fakeRun{}).on("launchctl print system/dev.x", "system/dev.x = {\n\tstate = running\n\tpid = 42\n}\n")
	s, err := newTestLaunchd(f).Status(t.Context(), ScopeSystem, "dev.x")
	if err != nil || s.StartedAt == nil || !s.StartedAt.Equal(fixtureNow.Add(-time.Hour)) {
		t.Fatalf("%+v %v", s, err)
	}
}

func TestLaunchdLogFiles(t *testing.T) {
	dir := t.TempDir()
	out, errf := filepath.Join(dir, "x.out"), filepath.Join(dir, "x.err")
	os.WriteFile(out, []byte("1\n2\n3\n4\n5\n"), 0o600)
	os.WriteFile(errf, []byte("e1\ne2\n"), 0o600)
	print := fmt.Sprintf("gui/501/x = {\n\tstate = not running\n\tstdout path = %s\n\tstderr path = %s\n}\n", out, errf)
	res, err := newTestLaunchd((&fakeRun{}).on("launchctl print gui/501/x", print)).Log(t.Context(), ScopeUser, "x", 3)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, l := range res.Lines {
		got = append(got, l.Stream+":"+l.Text)
	}
	if strings.Join(got, ",") != "stdout:3,stdout:4,stdout:5,stderr:e1,stderr:e2" || res.Source != SourceFiles || !strings.Contains(res.Note, "last written") {
		t.Fatalf("%v %+v", got, res)
	}
}

func TestLaunchdLogOddFiles(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{dir, fifo, filepath.Join(dir, "missing")} {
		print := fmt.Sprintf("gui/501/x = {\n\tstdout path = %s\n}\n", path)
		res, err := newTestLaunchd((&fakeRun{}).on("launchctl print gui/501/x", print)).Log(t.Context(), ScopeUser, "x", 3)
		if err != nil || len(res.Lines) != 0 || res.Note == "" {
			t.Fatalf("%s: %+v %v", path, res, err)
		}
	}
}

func TestLaunchdLogNoFiles(t *testing.T) {
	res, err := newTestLaunchd((&fakeRun{}).on("launchctl print gui/501/x", "gui/501/x = {\n\tstate = not running\n}\n")).Log(t.Context(), ScopeUser, "x", 3)
	if err != nil || res.Source != SourceNone || !strings.Contains(res.Note, "does not write its output to a file") {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestLaunchdLogTailsLargeFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "big.out")
	var b strings.Builder
	for i := range 200000 {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	os.WriteFile(path, []byte(b.String()), 0o600)
	print := fmt.Sprintf("gui/501/x = {\n\tstdout path = %s\n}\n", path)
	res, _ := newTestLaunchd((&fakeRun{}).on("launchctl print gui/501/x", print)).Log(t.Context(), ScopeUser, "x", 2)
	if len(res.Lines) != 2 || res.Lines[1].Text != "line 199999" || !res.Truncated {
		t.Fatalf("%+v", res)
	}
}
