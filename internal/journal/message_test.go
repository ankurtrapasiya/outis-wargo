// SPDX-License-Identifier: AGPL-3.0-only

package journal

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMessage(t *testing.T) {
	for in, want := range map[string]string{
		`"hello"`:   "hello",
		`[104,105]`: "hi",
		`[104,255]`: "h\uFFFD",
		`null`:      "",
	} {
		if got := Message(json.RawMessage(in)); got != want {
			t.Errorf("Message(%s) = %q, want %q", in, got, want)
		}
	}
}

func TestPermissionNote(t *testing.T) {
	for stderr, limited := range map[string]bool{
		"Hint: You are currently not seeing messages from other users and the system.\n": true,
		"No journal files were opened due to insufficient permissions.\n":                true,
		"": false, "Failed to add match 'x': Invalid argument\n": false,
	} {
		if got := PermissionNote(stderr, "kushal"); (got != "") != limited || (limited && !strings.Contains(got, "kushal")) {
			t.Errorf("%q: %q", stderr, got)
		}
	}
}
