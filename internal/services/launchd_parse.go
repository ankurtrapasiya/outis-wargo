// SPDX-License-Identifier: AGPL-3.0-only

package services

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// launchdNote explains the fields launchd does not keep.
const launchdNote = "launchd does not record when a job stopped or last ran."

type domainRow struct {
	Label    string
	PID      int
	LastExit *int // negative: killed by that signal; nil: never exited
}

// jobFiles are the files a job's output goes to. They stay out of Service:
// paths are not returned to agents.
type jobFiles struct{ Stdout, Stderr string }

// parseDomainServices reads the services block of `launchctl print
// <domain>`, whose rows are "PID LAST-EXIT LABEL" (PID 0: not running,
// LAST-EXIT "-": never exited).
func parseDomainServices(b []byte) []domainRow {
	var rows []domainRow
	in := false
	for line := range strings.Lines(string(b)) {
		trimmed := strings.TrimSpace(line)
		switch {
		case !in:
			in = trimmed == "services = {"
			continue
		case trimmed == "}":
			return rows
		}
		f := strings.Fields(trimmed)
		if len(f) != 3 {
			continue
		}
		pid, err := strconv.Atoi(f[0])
		if err != nil {
			continue
		}
		r := domainRow{Label: f[2], PID: pid}
		if n, err := strconv.Atoi(f[1]); err == nil {
			r.LastExit = &n
		}
		rows = append(rows, r)
	}
	return rows
}

// jobFromPrint reads `launchctl print <domain>/<label>`. Only the
// top-level keys below and the calendar trigger descriptors are read;
// every other block (arguments, the environments) is skipped.
func jobFromPrint(b []byte, scope Scope, now time.Time) (Service, jobFiles, error) {
	text := string(b)
	if strings.Contains(text, "Could not find service") {
		return Service{}, jobFiles{}, ErrNotFound
	}
	s := Service{Scope: scope, Kind: "job", LogSource: SourceNone}
	var files jobFiles
	var calendars []map[string]int
	var interval, signal string
	var exitCode *int
	var cal map[string]int
	var block []string // names of the open blocks
	stream := ""       // the stream of the trigger being read
	for line := range strings.Lines(text) {
		t := strings.TrimSpace(line)
		if t == "" {
			continue
		}
		if t == "}" {
			if len(block) > 0 {
				if block[len(block)-1] == "descriptor" && cal != nil && stream == "com.apple.launchd.calendarinterval" {
					calendars = append(calendars, cal)
				}
				block = block[:len(block)-1]
			}
			continue
		}
		k, v, _ := strings.Cut(t, " = ")
		if strings.HasSuffix(t, "{") {
			name := strings.TrimSuffix(strings.TrimSuffix(t, "{"), " = ")
			name = strings.TrimSuffix(strings.TrimSpace(name), " =>")
			if len(block) == 0 {
				s.Name = name[strings.LastIndexByte(name, '/')+1:]
			}
			if name == "descriptor" {
				cal = map[string]int{}
			}
			block = append(block, name)
			continue
		}
		if len(block) == 1 {
			switch k {
			case "state":
				s.Detail = v
			case "pid":
				s.PID, _ = strconv.Atoi(v)
			case "last exit code":
				if n, err := strconv.Atoi(v); err == nil {
					exitCode = &n
				}
			case "last terminating signal":
				signal = v
			case "stdout path":
				files.Stdout = v
			case "stderr path":
				files.Stderr = v
			case "run interval":
				interval = v
			}
			continue
		}
		if len(block) > 0 && block[len(block)-1] == "descriptor" {
			if key, val, ok := strings.Cut(t, " => "); ok {
				if n, err := strconv.Atoi(val); err == nil {
					cal[strings.Trim(key, `"`)] = n
				}
			}
			continue
		}
		if k == "stream" {
			stream = v
		}
	}

	switch {
	case signal != "":
		s.Result, s.LastExit = "signal", &Exit{Signal: launchdSignal(signal)}
	case exitCode != nil && *exitCode != 0:
		s.Result, s.LastExit = "exit-code", &Exit{Code: exitCode}
	case exitCode != nil:
		s.Result, s.LastExit = "success", &Exit{Code: exitCode}
	}
	scheduled := len(calendars) > 0 || interval != ""
	switch {
	case s.PID > 0:
		s.State = StateRunning
	case s.Result == "signal" || s.Result == "exit-code":
		s.State = StateFailed
	case scheduled:
		s.State = StateWaiting
	default:
		s.State = StateInactive
	}
	if scheduled {
		s.Timer = &Timer{Schedule: launchdSchedule(calendars, interval)}
		for _, c := range calendars {
			if next := nextCalendarRun(c, now); !next.IsZero() && (s.Timer.NextRun == nil || next.Before(*s.Timer.NextRun)) {
				s.Timer.NextRun = &next
			}
		}
	}
	if files.Stdout != "" || files.Stderr != "" {
		s.LogSource = SourceFiles
	}
	if s.State != StateRunning {
		s.Note = launchdNote
	}
	return s, files, nil
}

// darwinSignals is macOS's signal numbering, which differs from Linux's.
var darwinSignals = [...]string{1: "SIGHUP", "SIGINT", "SIGQUIT", "SIGILL", "SIGTRAP", "SIGABRT", "SIGEMT", "SIGFPE",
	"SIGKILL", "SIGBUS", "SIGSEGV", "SIGSYS", "SIGPIPE", "SIGALRM", "SIGTERM", "SIGURG", "SIGSTOP", "SIGTSTP",
	"SIGCONT", "SIGCHLD", "SIGTTIN", "SIGTTOU", "SIGIO", "SIGXCPU", "SIGXFSZ", "SIGVTALRM", "SIGPROF", "SIGWINCH",
	"SIGINFO", "SIGUSR1", "SIGUSR2"}

func darwinSignal(n int) string {
	if n > 0 && n < len(darwinSignals) {
		return darwinSignals[n]
	}
	return "signal " + strconv.Itoa(n)
}

// launchdSignal turns "Killed: 9" into "SIGKILL"; text it cannot read is
// kept as it is.
func launchdSignal(v string) string {
	i := strings.LastIndexByte(v, ':')
	if n, err := strconv.Atoi(strings.TrimSpace(v[i+1:])); err == nil {
		return darwinSignal(n)
	}
	return v
}

var weekdays = [...]string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"}

// launchdSchedule describes calendar entries ("every day at 03:00") and a
// run interval ("every 3600 seconds").
func launchdSchedule(calendars []map[string]int, interval string) string {
	var out []string
	for _, c := range calendars {
		var parts []string
		if m, ok := c["Month"]; ok && m >= 1 && m <= 12 {
			parts = append(parts, "in "+time.Month(m).String())
		}
		if d, ok := c["Day"]; ok {
			parts = append(parts, fmt.Sprintf("on day %d", d))
		}
		if w, ok := c["Weekday"]; ok && w >= 0 && w <= 7 {
			parts = append(parts, "on "+weekdays[w])
		}
		if len(parts) == 0 {
			parts = append(parts, "every day")
		}
		h, hok := c["Hour"]
		m, mok := c["Minute"]
		switch {
		case hok && mok:
			parts = append(parts, fmt.Sprintf("at %02d:%02d", h, m))
		case mok:
			parts = append(parts, fmt.Sprintf("at minute %d of every hour", m))
		case hok:
			parts = append(parts, fmt.Sprintf("every minute of hour %d", h))
		}
		out = append(out, strings.Join(parts, " "))
	}
	if interval != "" {
		out = append(out, "every "+interval)
	}
	return strings.Join(out, ", ")
}

// nextCalendarRun is the first minute after now that matches a
// StartCalendarInterval entry, in now's location. Unset keys match
// anything; Weekday 0 and 7 are Sunday; as in cron, when both Day and
// Weekday are set either may match. It looks at most five years ahead
// (a February 29 entry) and returns the zero time when nothing matches.
func nextCalendarRun(c map[string]int, now time.Time) time.Time {
	match := func(key string, v int) bool {
		want, ok := c[key]
		return !ok || want == v
	}
	dayOK := func(d time.Time) bool {
		_, hasDay := c["Day"]
		_, hasWeekday := c["Weekday"]
		wd := int(d.Weekday())
		weekdayOK := match("Weekday", wd) || (wd == 0 && match("Weekday", 7))
		if hasDay && hasWeekday {
			return match("Day", d.Day()) || weekdayOK
		}
		return match("Day", d.Day()) && weekdayOK
	}
	hours, minutes := []int{}, []int{}
	for h := range 24 {
		if match("Hour", h) {
			hours = append(hours, h)
		}
	}
	for m := range 60 {
		if match("Minute", m) {
			minutes = append(minutes, m)
		}
	}
	y, mo, d := now.Date()
	for i := range 5 * 366 {
		day := time.Date(y, mo, d+i, 0, 0, 0, 0, now.Location())
		if !match("Month", int(day.Month())) || !dayOK(day) {
			continue
		}
		for _, h := range hours {
			for _, m := range minutes {
				if t := time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, now.Location()); t.After(now) {
					return t
				}
			}
		}
	}
	return time.Time{}
}

// hiddenLabel says whether a job is left out of a list unless all jobs
// are asked for: Apple's own and those apps launch for themselves.
func hiddenLabel(label string) bool {
	return strings.HasPrefix(label, "com.apple.") || strings.HasPrefix(label, "application.")
}
