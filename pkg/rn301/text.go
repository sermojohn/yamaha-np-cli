package rn301

import (
	"strings"
	"unicode/utf8"
)

// repairText fixes the two encoding faults of net-radio text: UTF-8 bytes
// delivered as Latin-1 characters ("PÃ¤ev" → "Päev") and an "&" escaped
// twice, which survives XML decoding as "&amp;".
func repairText(s string) string {
	s = fixMojibake(s)
	return strings.ReplaceAll(s, "&amp;", "&")
}

func fixMojibake(s string) string {
	b := make([]byte, 0, len(s))
	high := false
	for _, r := range s {
		if r > 0xFF {
			return s // real non-Latin-1 text: already correct
		}
		if r >= 0x80 {
			high = true
		}
		b = append(b, byte(r))
	}
	if !high || !utf8.Valid(b) {
		return s
	}
	return string(b)
}
