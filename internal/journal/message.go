// SPDX-License-Identifier: AGPL-3.0-only

// Package journal holds helpers for reading journalctl's JSON output.
package journal

import (
	"encoding/json"
	"strings"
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

// PermissionNote explains, from journalctl's stderr, that account can see
// only its own messages; "" when the whole journal was readable.
func PermissionNote(stderr, account string) string {
	if strings.Contains(stderr, "not seeing messages from other users and the system") ||
		strings.Contains(stderr, "No journal files were opened due to insufficient permissions") {
		return LimitedNote(account)
	}
	return ""
}

// LimitedNote says that account sees only its own journal messages.
func LimitedNote(account string) string {
	return "Only messages from " + account + " are visible. Add the account to the systemd-journal group to see system messages."
}
