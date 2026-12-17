// SPDX-License-Identifier: AGPL-3.0-only

package services

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

var (
	// unitRe allows systemd's own escapes (\x2d) and nothing a shell, a
	// journal match (= +) or a path (/) could read specially.
	unitRe  = regexp.MustCompile(`^(?:[A-Za-z0-9:_.@-]|\\x[0-9a-f]{2}){1,250}\.(service|timer|socket)$`)
	labelRe = regexp.MustCompile(`^[A-Za-z0-9_@][A-Za-z0-9._@-]{0,254}$`)

	otherUnitTypes = []string{".device", ".mount", ".automount", ".swap", ".target", ".path", ".slice", ".scope"}
)

// CheckUnit validates a systemd unit name and returns it canonical: a
// name without a unit type gets ".service". Only services, timers and
// sockets are accepted.
func CheckUnit(name string) (string, error) {
	for _, t := range otherUnitTypes {
		if strings.HasSuffix(name, t) {
			return "", errors.New("only services, timers and sockets can be read")
		}
	}
	if !strings.HasSuffix(name, ".service") && !strings.HasSuffix(name, ".timer") && !strings.HasSuffix(name, ".socket") {
		name += ".service"
	}
	// systemd caps unit names at 255 bytes.
	if len(name) > 255 || strings.HasPrefix(name, "-") || strings.HasPrefix(name, ".") || !unitRe.MatchString(name) {
		return "", errors.New("not a valid unit name")
	}
	return name, nil
}

// CheckLabel validates a launchd job label.
func CheckLabel(label string) (string, error) {
	if !labelRe.MatchString(label) {
		return "", errors.New("not a valid job label")
	}
	return label, nil
}

// SafeName says whether name is acceptable to either check.
func SafeName(name string) bool {
	_, uerr := CheckUnit(name)
	_, lerr := CheckLabel(name)
	return uerr == nil || lerr == nil
}

// linuxSignals is Linux's generic signal numbering, shared by amd64 and
// arm64. It is fixed here rather than taken from syscall so that parsing
// does not depend on the OS the parser runs on.
var linuxSignals = [...]string{1: "SIGHUP", "SIGINT", "SIGQUIT", "SIGILL", "SIGTRAP", "SIGABRT", "SIGBUS", "SIGFPE",
	"SIGKILL", "SIGUSR1", "SIGSEGV", "SIGUSR2", "SIGPIPE", "SIGALRM", "SIGTERM", "SIGSTKFLT", "SIGCHLD", "SIGCONT",
	"SIGSTOP", "SIGTSTP", "SIGTTIN", "SIGTTOU", "SIGURG", "SIGXCPU", "SIGXFSZ", "SIGVTALRM", "SIGPROF", "SIGWINCH",
	"SIGIO", "SIGPWR", "SIGSYS"}

func linuxSignal(n int) string {
	if n > 0 && n < len(linuxSignals) {
		return linuxSignals[n]
	}
	return "signal " + strconv.Itoa(n)
}
