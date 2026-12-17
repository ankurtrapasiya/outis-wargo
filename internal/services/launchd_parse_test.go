// SPDX-License-Identifier: AGPL-3.0-only

package services

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// macOSVersion is the fixture directory, captured with
// testdata/capture-launchd.sh.
const macOSVersion = "27"

var fixtureNow = time.Date(2026, 12, 17, 4, 0, 0, 0, time.UTC)

func job(t *testing.T, name string) (Service, jobFiles) {
	t.Helper()
	s, f, err := jobFromPrint(fixture(t, "launchd", macOSVersion, name), ScopeUser, fixtureNow)
	if err != nil {
		t.Fatal(err)
	}
	return s, f
}

func TestParseDomainServices(t *testing.T) {
	rows := parseDomainServices(fixture(t, "launchd", macOSVersion, "domain-gui.txt"))
	byLabel := map[string]domainRow{}
	for _, r := range rows {
		byLabel[r.Label] = r
	}
	fail, kill, cal := byLabel["dev.wargo.fixture-fail"], byLabel["dev.wargo.fixture-kill"], byLabel["dev.wargo.fixture-cal"]
	if fail.PID != 0 || fail.LastExit == nil || *fail.LastExit != 1 || kill.LastExit == nil || *kill.LastExit != -9 || cal.LastExit != nil {
		t.Fatalf("%+v", rows)
	}
	if sys := parseDomainServices(fixture(t, "launchd", macOSVersion, "domain-system.txt")); len(sys) != 3 {
		t.Fatalf("%+v", sys)
	}
}

func TestJobFromPrintFailed(t *testing.T) {
	s, f := job(t, "job-fail.txt")
	if s.Name != "dev.wargo.fixture-fail" || s.Kind != "job" || s.State != StateFailed || s.Result != "exit-code" ||
		s.LastExit == nil || s.LastExit.Code == nil || *s.LastExit.Code != 1 || s.LogSource != SourceFiles ||
		s.StoppedAt != nil || !strings.Contains(s.Note, "stopped") {
		t.Fatalf("%+v", s)
	}
	if f.Stdout != "/tmp/wargo-fixture/dev.wargo.fixture-fail.out" || f.Stderr != "/tmp/wargo-fixture/dev.wargo.fixture-fail.err" {
		t.Fatalf("%+v", f)
	}
}

func TestJobFromPrintSignal(t *testing.T) {
	s, _ := job(t, "job-kill.txt")
	if s.State != StateFailed || s.Result != "signal" || s.LastExit == nil || s.LastExit.Signal != "SIGKILL" {
		t.Fatalf("%+v", s)
	}
}

func TestJobFromPrintCalendar(t *testing.T) {
	s, _ := job(t, "job-cal.txt")
	want := time.Date(2026, 12, 18, 3, 0, 0, 0, time.UTC)
	if s.State != StateWaiting || s.Timer == nil || !strings.Contains(s.Timer.Schedule, "03:00") ||
		s.Timer.NextRun == nil || !s.Timer.NextRun.Equal(want) || s.LastExit != nil {
		t.Fatalf("%+v %+v", s, s.Timer)
	}
}

func TestJobFromPrintInterval(t *testing.T) {
	s, _ := job(t, "job-int.txt")
	if s.State != StateWaiting || s.Timer == nil || !strings.Contains(s.Timer.Schedule, "3600 seconds") || s.Timer.NextRun != nil {
		t.Fatalf("%+v %+v", s, s.Timer)
	}
}

func TestJobFromPrintNotFound(t *testing.T) {
	if _, _, err := jobFromPrint([]byte("Bad request.\nCould not find service \"x\" in domain for user gui: 501\n"), ScopeUser, fixtureNow); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

// Arguments and environments hold secrets; nothing from them may reach
// the model, even when the print output carries them.
func TestJobFromPrintNeverLeaks(t *testing.T) {
	in := "gui/501/x = {\n\tstate = running\n\tpid = 7\n\tprogram = /bin/x\n\targuments = {\n\t\t/bin/x\n\t\t--token\n\t\teyJabc\n\t}\n" +
		"\tenvironment = {\n\t\tTOKEN => s3cret\n\t}\n\tinherited environment = {\n\t\tAPI_KEY => k3y\n\t}\n" +
		"\tdefault environment = {\n\t\tPATH => /usr/bin\n\t}\n}\n"
	s, _, err := jobFromPrint([]byte(in), ScopeUser, fixtureNow)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(s)
	for _, secret := range []string{"eyJabc", "s3cret", "k3y", "/bin/x"} {
		if strings.Contains(string(b), secret) {
			t.Fatalf("%s leaked: %s", secret, b)
		}
	}
	if s.State != StateRunning || s.PID != 7 {
		t.Fatalf("%+v", s)
	}
}

func TestJobFromPrintUnknownKeys(t *testing.T) {
	in := "gui/501/y = {\n\tnew thing = 3\n\tnested = {\n\t\tdeeper = {\n\t\t\tstate = running\n\t\t}\n\t}\n\tstate = not running\n\tlast exit code = 0\n}\n"
	s, _, err := jobFromPrint([]byte(in), ScopeUser, fixtureNow)
	if err != nil || s.Name != "y" || s.State != StateInactive || s.Result != "success" {
		t.Fatalf("%+v %v", s, err)
	}
}

func TestNextCalendarRun(t *testing.T) {
	at := func(y int, m time.Month, d, h, min int) time.Time { return time.Date(y, m, d, h, min, 0, 0, time.UTC) }
	sunday := at(2026, 12, 20, 0, 0)
	for _, c := range []struct {
		desc map[string]int
		now  time.Time
		want time.Time
	}{
		{map[string]int{"Hour": 3, "Minute": 0}, at(2026, 12, 17, 4, 0), at(2026, 12, 18, 3, 0)},
		{map[string]int{"Hour": 3, "Minute": 0}, at(2026, 12, 17, 2, 0), at(2026, 12, 17, 3, 0)},
		{map[string]int{"Weekday": 0, "Hour": 0, "Minute": 0}, at(2026, 12, 17, 4, 0), sunday},
		{map[string]int{"Weekday": 7, "Hour": 0, "Minute": 0}, at(2026, 12, 17, 4, 0), sunday},
		{map[string]int{"Day": 31, "Hour": 0, "Minute": 0}, at(2026, 11, 15, 0, 0), at(2026, 12, 31, 0, 0)},
		{map[string]int{"Minute": 30}, at(2026, 12, 17, 4, 40), at(2026, 12, 17, 5, 30)},
	} {
		if got := nextCalendarRun(c.desc, c.now); !got.Equal(c.want) {
			t.Errorf("%v from %v: %v, want %v", c.desc, c.now, got, c.want)
		}
	}
}

func TestHiddenLabel(t *testing.T) {
	var shown []string
	for _, l := range []string{"com.apple.syncdefaultsd", "application.com.example.App.1.2", "homebrew.mxcl.redis", "dev.wargo.fixture-fail"} {
		if !hiddenLabel(l) {
			shown = append(shown, l)
		}
	}
	if !slices.Equal(shown, []string{"homebrew.mxcl.redis", "dev.wargo.fixture-fail"}) {
		t.Fatal(shown)
	}
}
