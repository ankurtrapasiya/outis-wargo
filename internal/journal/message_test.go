// SPDX-License-Identifier: AGPL-3.0-only

package journal

import (
	"encoding/json"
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
