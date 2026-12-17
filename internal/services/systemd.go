// SPDX-License-Identifier: AGPL-3.0-only

package services

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/user"
	"slices"
	"strconv"
	"strings"

	"github.com/kushalpandya/wargo/internal/host"
	"github.com/kushalpandya/wargo/internal/journal"
)

// showChunk is how many units one systemctl show call is given.
const showChunk = 100

type systemd struct {
	run       runner
	adminUID  func() int // -1 when no admin account is known
	adminName func() string
	// journalLimited says the system journal is hidden from Wargo, which
	// journalctl does not report.
	journalLimited func() bool
}

// NewSystemd reads systemd and the journal on this host.
func NewSystemd() Backend {
	return &systemd{run: hostRunner, adminUID: host.AdminUID, adminName: host.AdminName, journalLimited: journalLimited}
}

// journalLimited is true when Wargo runs natively as an account that may
// not read the system journal: not root and in none of the groups
// systemd grants it to.
func journalLimited() bool {
	if host.Container() || os.Geteuid() == 0 {
		return false
	}
	gids, _ := os.Getgroups()
	for _, gid := range gids {
		if g, err := user.LookupGroupId(strconv.Itoa(gid)); err == nil && slices.Contains([]string{"systemd-journal", "adm", "wheel"}, g.Name) {
			return false
		}
	}
	return true
}

func (*systemd) Kind() string                          { return "systemd" }
func (*systemd) CheckName(name string) (string, error) { return CheckUnit(name) }

func (*systemd) Available(context.Context) (bool, string) {
	if _, err := host.LookPath("systemctl"); err != nil {
		return false, "This host does not run systemd (systemctl not found)."
	}
	return true, ""
}

// systemctl runs systemctl for scope with a fixed locale and UTC times.
// User scope runs as the admin against their user manager.
func (d *systemd) systemctl(ctx context.Context, scope Scope, args ...string) ([]byte, []byte, error) {
	argv := []string{"systemctl"}
	env := []string{"LC_ALL=C", "TZ=UTC"}
	user := scope == ScopeUser
	if user {
		argv = append(argv, "--user")
		if host.Container() || os.Getenv("XDG_RUNTIME_DIR") == "" {
			env = append(env, "XDG_RUNTIME_DIR=/run/user/"+strconv.Itoa(d.adminUID()))
		}
	}
	return d.run(ctx, user, cmdEnv(user, env...), append(argv, args...)...)
}

var errNoUser = errors.New("no admin account")

func (d *systemd) userReady(scope Scope) error {
	if scope == ScopeUser && d.adminUID() < 0 {
		return errNoUser
	}
	return nil
}

func (d *systemd) List(ctx context.Context, scope Scope, failed, _ bool) (ListResult, error) {
	res := ListResult{Services: []Service{}}
	for _, sc := range scopes(scope) {
		list, err := d.list(ctx, sc, failed)
		switch {
		case err == nil:
			res.Services = append(res.Services, list...)
		case sc == ScopeUser:
			res.Notes = append(res.Notes, "User services are not shown: "+err.Error()+".")
		default:
			return res, err
		}
	}
	return res, nil
}

func (d *systemd) list(ctx context.Context, scope Scope, failed bool) ([]Service, error) {
	if err := d.userReady(scope); err != nil {
		return nil, err
	}
	args := []string{"list-units", "--all", "--plain", "--no-legend", "--no-pager", "--type=service,timer,socket"}
	if failed {
		args = append(args, "--state=failed")
	}
	out, stderr, err := d.systemctl(ctx, scope, args...)
	if err != nil {
		return nil, errors.New(firstLine(stderr, err))
	}
	var names []string
	for _, r := range parseListUnits(out) {
		if r.Load != "not-found" {
			names = append(names, r.Name)
		}
	}
	list := []Service{}
	for start := 0; start < len(names); start += showChunk {
		chunk := names[start:min(start+showChunk, len(names))]
		out, stderr, err := d.systemctl(ctx, scope, append([]string{"show", "-p", showProps, "--"}, chunk...)...)
		if err != nil {
			return nil, errors.New(firstLine(stderr, err))
		}
		for _, rec := range parseShow(out) {
			if s, err := serviceFromShow(rec, scope); err == nil {
				list = append(list, s)
			}
		}
	}
	return list, nil
}

// show reads one unit with props.
func (d *systemd) show(ctx context.Context, scope Scope, name, props string) (Service, error) {
	if err := d.userReady(scope); err != nil {
		return Service{}, ErrNotFound
	}
	out, stderr, err := d.systemctl(ctx, scope, "show", "-p", props, "--", name)
	if err != nil {
		if scope == ScopeUser {
			return Service{}, ErrNotFound // no user manager: nothing to find
		}
		return Service{}, errors.New(firstLine(stderr, err))
	}
	recs := parseShow(out)
	if len(recs) == 0 {
		return Service{}, ErrNotFound
	}
	return serviceFromShow(recs[0], scope)
}

func (d *systemd) Status(ctx context.Context, scope Scope, name string) (Service, error) {
	props := showProps
	if strings.HasSuffix(name, ".timer") {
		props += "," + timerProps
	}
	s, err := d.show(ctx, scope, name, props)
	if err != nil || s.Timer == nil || s.Timer.Triggers == "" {
		return s, err
	}
	if t, err := d.show(ctx, scope, s.Timer.Triggers, showProps); err == nil {
		s.Timer.TriggeredResult, s.Timer.TriggeredExit = t.Result, t.LastExit
	}
	return s, nil
}

func (d *systemd) Log(ctx context.Context, scope Scope, name string, lines int) (LogResult, error) {
	res := LogResult{Name: name, Scope: scope, Source: SourceJournal, Lines: []LogLine{}}
	// journalctl knows nothing of units, so make sure the unit exists.
	if _, err := d.show(ctx, scope, name, "LoadState"); err != nil {
		return res, err
	}
	// Auth lines are dropped after reading, so read more than asked.
	argv := []string{"journalctl", "--no-pager", "--quiet", "--output=json",
		"--output-fields=MESSAGE,PRIORITY,SYSLOG_IDENTIFIER,SYSLOG_FACILITY", "--reverse",
		"--lines=" + strconv.Itoa(min(4*lines, 2000))}
	if scope == ScopeUser {
		uid := "_UID=" + strconv.Itoa(d.adminUID())
		argv = append(argv, "_SYSTEMD_USER_UNIT="+name, uid, "+", "USER_UNIT="+name, uid)
	} else {
		argv = append(argv, "--unit="+name)
	}
	out, stderr, err := d.run(ctx, false, cmdEnv(false, "LC_ALL=C"), argv...)
	res.Lines, res.Hidden = parseJournalLines(bytes.NewReader(out), lines)
	res.Truncated = len(res.Lines) == lines
	note := journal.PermissionNote(string(stderr), d.adminName())
	if note == "" && scope == ScopeSystem && d.journalLimited() {
		note = journal.LimitedNote(d.adminName())
	}
	switch {
	case note != "":
		res.Note = note
	case err != nil && len(res.Lines) == 0:
		res.Note = "journalctl failed: " + firstLine(stderr, err)
	case res.Hidden > 0:
		res.Note = fmt.Sprintf(authNote, res.Hidden)
	}
	return res, nil
}
