// SPDX-License-Identifier: AGPL-3.0-only

package services

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/kushalpandya/wargo/internal/host"
)

// maxTail is how much of the end of a log file is read.
const maxTail = 1 << 20

type launchd struct {
	run       runner
	uid       func() int
	now       func() time.Time
	procStart func(pid int) (time.Time, error)
}

// NewLaunchd reads launchd on this Mac. Wargo runs natively as the admin
// there, so the user domain is its own.
func NewLaunchd() Backend {
	return &launchd{run: hostRunner, uid: host.AdminUID, now: time.Now, procStart: procStart}
}

func (*launchd) Kind() string                          { return "launchd" }
func (*launchd) CheckName(name string) (string, error) { return CheckLabel(name) }

func (*launchd) Available(context.Context) (bool, string) {
	if _, err := host.LookPath("launchctl"); err != nil {
		return false, "launchctl not found."
	}
	return true, ""
}

// print runs `launchctl print` on the scope's domain, or on one job in it
// when label is set. The user domain is gui/<uid>, or user/<uid> when
// there is no GUI session.
func (l *launchd) print(ctx context.Context, scope Scope, label string) ([]byte, error) {
	domains := []string{"system"}
	if scope == ScopeUser {
		uid := strconv.Itoa(l.uid())
		domains = []string{"gui/" + uid, "user/" + uid}
	}
	var err error
	for _, d := range domains {
		target := d
		if label != "" {
			target += "/" + label
		}
		out, stderr, rerr := l.run(ctx, false, nil, "launchctl", "print", target)
		if rerr == nil {
			return out, nil
		}
		notFound := []byte("Could not find service")
		if label != "" && (bytes.Contains(out, notFound) || bytes.Contains(stderr, notFound)) {
			err = ErrNotFound
			continue
		}
		err = errors.New(host.FirstLine(string(stderr), rerr))
	}
	return nil, err
}

func (l *launchd) List(ctx context.Context, scope Scope, failed, all bool) (ListResult, error) {
	res := ListResult{Services: []Service{}}
	for _, sc := range scopes(scope) {
		out, err := l.print(ctx, sc, "")
		if err != nil {
			if sc == ScopeUser {
				res.Notes = append(res.Notes, "User jobs are not shown: "+err.Error()+".")
				continue
			}
			return res, err
		}
		for _, r := range parseDomainServices(out) {
			if !all && hiddenLabel(r.Label) {
				continue
			}
			s := Service{Name: r.Label, Scope: sc, Kind: "job", PID: r.PID}
			var signal string
			code := r.LastExit
			if code != nil && *code < 0 { // the list shows a signal as its negative number
				signal, code = darwinSignal(-*code), nil
			}
			s.Result, s.LastExit = launchdExit(code, signal)
			s.State = launchdState(s.PID, s.Result, false)
			if failed && s.State != StateFailed {
				continue
			}
			res.Services = append(res.Services, s)
		}
	}
	return res, nil
}

func (l *launchd) job(ctx context.Context, scope Scope, label string) (Service, jobFiles, error) {
	out, err := l.print(ctx, scope, label)
	if err != nil {
		return Service{}, jobFiles{}, err
	}
	return jobFromPrint(out, scope, l.now())
}

func (l *launchd) Status(ctx context.Context, scope Scope, label string) (Service, error) {
	s, _, err := l.job(ctx, scope, label)
	if err == nil && s.PID > 0 {
		if t, perr := l.procStart(s.PID); perr == nil {
			s.StartedAt = &t
		}
	}
	return s, err
}

// Log tails the files the job writes its output to: launchd keeps no log
// of its own.
func (l *launchd) Log(ctx context.Context, scope Scope, label string, lines int) (LogResult, error) {
	res := LogResult{Name: label, Scope: scope, Source: SourceFiles, Lines: []LogLine{}}
	_, files, err := l.job(ctx, scope, label)
	if err != nil {
		return res, err
	}
	if files.Stdout == "" && files.Stderr == "" {
		res.Source = SourceNone
		res.Note = "This job does not write its output to a file, and launchd keeps no log of its own."
		return res, nil
	}
	var notes []string
	streams := []struct{ name, path string }{{"stdout", files.Stdout}, {"stderr", files.Stderr}}
	for i, st := range streams {
		// A job often sends both streams to one file.
		if st.path == "" || (i == 1 && st.path == files.Stdout) {
			continue
		}
		text, mod, cut, err := tail(st.path, lines)
		if err != nil {
			notes = append(notes, fmt.Sprintf("Its %s file cannot be read: %v.", st.name, err))
			continue
		}
		notes = append(notes, fmt.Sprintf("Its %s file was last written %s.", st.name, mod.Format(time.RFC3339)))
		res.Truncated = res.Truncated || cut
		for _, t := range text {
			res.Lines = append(res.Lines, LogLine{Stream: st.name, Text: t})
		}
	}
	res.Note = strings.Join(notes, " ")
	return res, nil
}

// tail returns the last n lines of a regular file, reading at most its
// last maxTail bytes; cut says whether older lines were left out.
func tail(path string, n int) (lines []string, mod time.Time, cut bool, err error) {
	// O_NONBLOCK: opening a FIFO would otherwise wait for a writer.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, mod, false, errors.Unwrap(err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, mod, false, err
	}
	if !st.Mode().IsRegular() {
		return nil, mod, false, errors.New("not a regular file")
	}
	off := max(st.Size()-maxTail, 0)
	b, err := io.ReadAll(io.NewSectionReader(f, off, st.Size()-off))
	if err != nil {
		return nil, mod, false, err
	}
	if off > 0 { // the first line read is likely partial
		_, b, _ = bytes.Cut(b, []byte("\n"))
	}
	all := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(all) == 1 && all[0] == "" {
		all = nil
	}
	cut = off > 0 || len(all) > n
	for _, l := range all[max(len(all)-n, 0):] {
		lines = append(lines, capLine(l))
	}
	return lines, st.ModTime(), cut, nil
}

// launchdExit is a job's result and last exit from its exit code (nil if
// it never exited) or terminating signal.
func launchdExit(code *int, signal string) (string, *Exit) {
	switch {
	case signal != "":
		return "signal", &Exit{Signal: signal}
	case code == nil:
		return "", nil
	case *code != 0:
		return "exit-code", &Exit{Code: code}
	}
	return "success", &Exit{Code: code}
}

func launchdState(pid int, result string, scheduled bool) string {
	switch {
	case pid > 0:
		return StateRunning
	case result == "signal" || result == "exit-code":
		return StateFailed
	case scheduled:
		return StateWaiting
	}
	return StateInactive
}
