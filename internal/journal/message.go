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
