// SPDX-License-Identifier: AGPL-3.0-only

// Package services reports the host's background services (systemd units
// on Linux, launchd jobs on macOS) read-only: what exists, how each last
// ended, and what it logged.
package services

import (
	"errors"
	"time"
)

// Scope is the service manager a service belongs to.
type Scope string

const (
	ScopeSystem Scope = "system"
	ScopeUser   Scope = "user"
)

// Service states, the same on every platform.
const (
	StateRunning  = "running"
	StateWaiting  = "waiting" // a timer or scheduled job between runs
	StateInactive = "inactive"
	StateFailed   = "failed"
	StateStarting = "starting"
	StateStopping = "stopping"
	StateUnknown  = "unknown"
)

// Log sources.
const (
	SourceJournal = "journal"
	SourceFiles   = "files"
	SourceNone    = "none"
)

// Exit is how a process last ended: an exit code or a signal.
type Exit struct {
	Code   *int   `json:"code,omitempty"`
	Signal string `json:"signal,omitempty"`
}

// Timer describes when a timer or scheduled job runs.
type Timer struct {
	Schedule string     `json:"schedule,omitempty"`
	LastRun  *time.Time `json:"lastRun,omitempty"`
	NextRun  *time.Time `json:"nextRun,omitempty"`
	// Triggers is the unit the timer starts, with that unit's last result.
	Triggers        string `json:"triggers,omitempty"`
	TriggeredResult string `json:"triggeredResult,omitempty"`
	TriggeredExit   *Exit  `json:"triggeredExit,omitempty"`
}

// Service is one systemd unit or launchd job. Fields a platform cannot
// supply are left out, and Note says why.
type Service struct {
	Name        string     `json:"name"`
	Scope       Scope      `json:"scope"`
	Kind        string     `json:"kind"` // service, timer, socket or job (launchd)
	Description string     `json:"description,omitempty"`
	State       string     `json:"state"`
	Detail      string     `json:"detail,omitempty"` // the platform's own sub-state
	Result      string     `json:"result,omitempty"`
	LastExit    *Exit      `json:"lastExit,omitempty"`
	PID         int        `json:"pid,omitempty"`
	StartedAt   *time.Time `json:"startedAt,omitempty"`
	StoppedAt   *time.Time `json:"stoppedAt,omitempty"`
	Restarts    *int       `json:"restarts,omitempty"`
	Timer       *Timer     `json:"timer,omitempty"`
	LogSource   string     `json:"logSource,omitempty"`
	Note        string     `json:"note,omitempty"`
}

// LogLine is one line a service wrote.
type LogLine struct {
	At     *time.Time `json:"at,omitempty"`
	Level  string     `json:"level,omitempty"`  // journal priority name
	Stream string     `json:"stream,omitempty"` // stdout or stderr (launchd)
	Text   string     `json:"text"`
}

// ListResult is the answer to a list query.
type ListResult struct {
	Services []Service `json:"services"`
	Notes    []string  `json:"notes,omitempty"`
}

// LogResult is the last lines of one service's log.
type LogResult struct {
	Name      string    `json:"name"`
	Scope     Scope     `json:"scope"`
	Source    string    `json:"source"`
	Lines     []LogLine `json:"lines"`
	Truncated bool      `json:"truncated,omitempty"`
	Hidden    int       `json:"hidden,omitempty"`
	Note      string    `json:"note,omitempty"`
}

// ErrNotFound is returned for a service the manager does not know.
var ErrNotFound = errors.New("service not found")
