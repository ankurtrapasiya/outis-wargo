// SPDX-License-Identifier: AGPL-3.0-only

// Package journal holds helpers for reading journalctl's JSON output.
package journal

import (
	"encoding/json"
	"os"
	"os/user"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/kushalpandya/wargo/internal/host"
)

// Message decodes MESSAGE, which journalctl emits as a string, or as an
// array of bytes when it isn't valid UTF-8.
func Message(m json.RawMessage) string {
	var s string
	if json.Unmarshal(m, &s) == nil {
		return s
	}
	var ints []int
	if json.Unmarshal(m, &ints) == nil {
		b := make([]byte, 0, len(ints))
		for _, i := range ints {
			b = append(b, byte(i))
		}
		return strings.ToValidUTF8(string(b), "\uFFFD")
	}
	return ""
}

// AccessNote explains that account sees only its own journal messages,
// from journalctl's stderr or, as journalctl often says nothing, from
// limited; "" when the whole journal is readable.
func AccessNote(stderr, account string, limited bool) string {
	if limited || strings.Contains(stderr, "not seeing messages from other users and the system") ||
		strings.Contains(stderr, "No journal files were opened due to insufficient permissions") {
		return "Only messages from " + account + " are visible. Add the account to the systemd-journal group to see system messages."
	}
	return ""
}

// Limited says the system journal is hidden from Wargo: it runs natively
// as an account that is not root and in none of the groups systemd grants
// the journal to. A process's groups do not change, so it is asked once.
var Limited = sync.OnceValue(func() bool {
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
})
