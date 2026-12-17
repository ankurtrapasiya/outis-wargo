// SPDX-License-Identifier: AGPL-3.0-only

package services

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kushalpandya/wargo/internal/journal"
)

// showProps and timerProps are the only properties ever asked of
// systemctl show. Command lines and environments (ExecStart=,
// Environment=) are never requested: they are where secrets live.
const (
	showProps  = "Id,Description,LoadState,ActiveState,SubState,Result,ExecMainCode,ExecMainStatus,ExecMainPID,MainPID,NRestarts,ActiveEnterTimestamp,InactiveEnterTimestamp,StateChangeTimestamp,UnitFileState"
	timerProps = "TimersCalendar,TimersMonotonic,LastTriggerUSec,NextElapseUSecRealtime,Unit"
)

// authNote reports dropped lines of facilities auth (4) and authpriv (10).
const authNote = "%d lines hidden: login and authentication records"

type listRow struct{ Name, Load, Active, Sub string }

// parseListUnits reads `systemctl list-units --plain --no-legend`.
func parseListUnits(b []byte) []listRow {
	var rows []listRow
	for line := range strings.Lines(string(b)) {
		f := strings.Fields(line)
		if len(f) > 0 && f[0] == "●" { // marks a unit that failed to load
			f = f[1:]
		}
		if len(f) < 4 {
			continue
		}
		rows = append(rows, listRow{Name: f[0], Load: f[1], Active: f[2], Sub: f[3]})
	}
	return rows
}

// parseShow reads `systemctl show` output for one or more units: KEY=VALUE
// lines, one blank line between units.
func parseShow(b []byte) []map[string]string {
	var recs []map[string]string
	var cur map[string]string
	for line := range strings.Lines(string(b)) {
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			cur = nil
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		if cur == nil {
			cur = map[string]string{}
			recs = append(recs, cur)
		}
		cur[k] = v
	}
	return recs
}

func serviceFromShow(rec map[string]string, scope Scope) (Service, error) {
	if rec["LoadState"] == "not-found" {
		return Service{}, ErrNotFound
	}
	s := Service{Name: rec["Id"], Scope: scope, Description: rec["Description"], Detail: rec["SubState"],
		Result: rec["Result"], LogSource: SourceJournal}
	s.Kind = s.Name[strings.LastIndexByte(s.Name, '.')+1:]
	s.State = systemdState(rec["ActiveState"], s.Kind)
	s.LastExit = mainExit(rec["ExecMainCode"], rec["ExecMainStatus"])
	if pid, _ := strconv.Atoi(rec["MainPID"]); pid > 0 {
		s.PID = pid
	}
	s.StartedAt = parseSystemdTime(rec["ActiveEnterTimestamp"])
	if s.State == StateInactive || s.State == StateFailed {
		s.StoppedAt = parseSystemdTime(rec["InactiveEnterTimestamp"])
	}
	if n, err := strconv.Atoi(rec["NRestarts"]); err == nil {
		s.Restarts = &n
	}
	if s.Kind == "timer" {
		s.Timer = &Timer{Schedule: timerSchedule(rec["TimersCalendar"], rec["TimersMonotonic"]),
			LastRun: parseSystemdTime(rec["LastTriggerUSec"]), NextRun: parseSystemdTime(rec["NextElapseUSecRealtime"]),
			Triggers: rec["Unit"]}
	}
	return s, nil
}

func systemdState(active, kind string) string {
	switch active {
	case "active", "reloading":
		if kind == "timer" {
			return StateWaiting
		}
		return StateRunning
	case "inactive":
		return StateInactive
	case "failed":
		return StateFailed
	case "activating":
		return StateStarting
	case "deactivating":
		return StateStopping
	}
	return StateUnknown
}

// mainExit reads ExecMainCode (a CLD_* code: 1 exited, 2 killed, 3
// dumped core) and ExecMainStatus (the exit code or signal number).
func mainExit(code, status string) *Exit {
	n, err := strconv.Atoi(status)
	if err != nil {
		return nil
	}
	switch code {
	case "1":
		return &Exit{Code: &n}
	case "2", "3":
		return &Exit{Signal: linuxSignal(n)}
	}
	return nil
}

// timerSchedule turns TimersCalendar and TimersMonotonic, such as
// "{ OnCalendar=*-*-* 03:00:00 ; next_elapse=... }", into
// "OnCalendar=*-*-* 03:00:00".
func timerSchedule(vals ...string) string {
	var out []string
	for _, v := range vals {
		for entry := range strings.SplitSeq(v, "}") {
			first, _, _ := strings.Cut(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(entry), "{")), ";")
			if first = strings.TrimSpace(first); first != "" {
				out = append(out, first)
			}
		}
	}
	return strings.Join(out, ", ")
}

// parseSystemdTime reads a timestamp property. systemctl runs with TZ=UTC,
// so formatted times are in UTC; an all-digit value is microseconds since
// the epoch. Empty, "n/a" and 0 mean never.
func parseSystemdTime(v string) *time.Time {
	if v == "" || v == "n/a" || v == "0" {
		return nil
	}
	if us, err := strconv.ParseInt(v, 10, 64); err == nil {
		t := time.UnixMicro(us).UTC()
		return &t
	}
	t, err := time.ParseInLocation("Mon 2006-01-02 15:04:05 MST", v, time.UTC)
	if err != nil {
		return nil
	}
	return &t
}

var priorities = [...]string{"emerg", "alert", "crit", "err", "warning", "notice", "info", "debug"}

// parseJournalLines reads `journalctl --reverse --output=json
// --lines=<limit>` and returns the newest n lines, oldest first. Lines
// with facility auth (4) or authpriv (10) are dropped; hidden counts those
// newer than the oldest line returned. truncated says older lines exist.
func parseJournalLines(r io.Reader, n, limit int) (lines []LogLine, hidden int, truncated bool) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	entries := 0
	for len(lines) < n && sc.Scan() {
		entries++
		var e struct {
			Message  json.RawMessage `json:"MESSAGE"`
			Priority string          `json:"PRIORITY"`
			Facility string          `json:"SYSLOG_FACILITY"`
			TS       string          `json:"__REALTIME_TIMESTAMP"`
		}
		if json.Unmarshal(bytes.TrimSpace(sc.Bytes()), &e) != nil {
			continue
		}
		if e.Facility == "4" || e.Facility == "10" {
			hidden++
			continue
		}
		l := LogLine{Text: capLine(journal.Message(e.Message)), At: parseSystemdTime(e.TS)}
		if p, err := strconv.Atoi(e.Priority); err == nil && p >= 0 && p < len(priorities) {
			l.Level = priorities[p]
		}
		lines = append(lines, l)
	}
	truncated = entries >= limit || (len(lines) == n && sc.Scan())
	slices.Reverse(lines)
	return lines, hidden, truncated
}
