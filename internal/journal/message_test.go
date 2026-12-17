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

func TestAccessNote(t *testing.T) {
	for _, c := range []struct {
		stderr  string
		limited bool
		want    bool
	}{
		{"No journal files were opened due to insufficient permissions.\n", false, true},
		{"Hint: You are currently not seeing messages from other users and the system.\n", false, true},
		// journalctl often says nothing when it hides the system journal.
		{"", true, true},
		{"", false, false},
		{"Failed to add match 'x': Invalid argument\n", false, false},
	} {
		if got := AccessNote(c.stderr, "kushal", c.limited); (got != "") != c.want || (c.want && !strings.Contains(got, "kushal")) {
			t.Errorf("%q %v: %q", c.stderr, c.limited, got)
		}
	}
}
