// SPDX-License-Identifier: AGPL-3.0-only

package services

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"
	"time"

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

// cmdTimeout bounds a host command: a wedged user bus or journal must not
// hold a request.
var cmdTimeout = 15 * time.Second

func hostRunner(ctx context.Context, asUser bool, env []string, argv ...string) ([]byte, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, cmdTimeout)
	defer cancel()
	cmd := host.CommandOpts(ctx, host.Opts{AsUser: asUser, Env: env}, argv...)
	cmd.WaitDelay = 5 * time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		err = fmt.Errorf("%s timed out after %s", argv[0], cmdTimeout)
	}
	return stdout.Bytes(), stderr.Bytes(), err
}

// maxLine caps one log line, so a binary or noisy log cannot push a
// response past what the MCP layer accepts.
const maxLine = 4096

// capLine returns s, cut to maxLine bytes with an ellipsis, as its own
// string (not a view into a larger buffer).
func capLine(s string) string {
	if len(s) <= maxLine {
		return strings.Clone(s)
	}
	return strings.ToValidUTF8(s[:maxLine], "") + "…"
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
