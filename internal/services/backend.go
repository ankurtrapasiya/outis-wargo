// SPDX-License-Identifier: AGPL-3.0-only

package services

import (
	"bytes"
	"context"
	"os"
	"strings"

	"github.com/kushalpandya/wargo/internal/host"
)

// Backend reads one platform's service manager.
type Backend interface {
	Kind() string // "systemd" or "launchd"
	Available(ctx context.Context) (bool, string)
	// CheckName validates a name and returns it canonical.
	CheckName(name string) (string, error)
	// List lists services; scope "" means both scopes.
	List(ctx context.Context, scope Scope, failed, all bool) (ListResult, error)
	Status(ctx context.Context, scope Scope, name string) (Service, error)
	Log(ctx context.Context, scope Scope, name string, lines int) (LogResult, error)
}

// runner runs argv on the host, as the admin when asUser, and returns its
// output. Tests replace it.
type runner func(ctx context.Context, asUser bool, env []string, argv ...string) (stdout, stderr []byte, err error)

func hostRunner(ctx context.Context, asUser bool, env []string, argv ...string) ([]byte, []byte, error) {
	cmd := host.CommandOpts(ctx, host.Opts{AsUser: asUser, Env: env}, argv...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	return stdout.Bytes(), stderr.Bytes(), err
}

// cmdEnv is the environment for a host command plus extra: the minimal
// host environment in container mode, Wargo's own natively.
func cmdEnv(asUser bool, extra ...string) []string {
	var env []string
	if host.Container() {
		var acct *host.Account
		if asUser {
			acct = host.Admin()
		}
		env = host.BaseEnv(acct)
	} else {
		env = os.Environ()
	}
	return append(env, extra...)
}

func scopes(s Scope) []Scope {
	if s == "" {
		return []Scope{ScopeSystem, ScopeUser}
	}
	return []Scope{s}
}

// firstLine is the first line of a command's stderr, or err.
func firstLine(stderr []byte, err error) string {
	l, _, _ := strings.Cut(strings.TrimSpace(string(stderr)), "\n")
	if l == "" && err != nil {
		return err.Error()
	}
	return l
}
