package record

import (
	"bytes"
	"strings"
)

const esc = '\x1b'

// stripColor removes the ANSI color codes from b in place. A code is ESC [,
// parameters and a letter. Any other use of ESC stays.
func stripColor(b []byte) []byte {
	i := bytes.IndexByte(b, esc)
	if i < 0 {
		return b
	}
	out := b[:i]
	for i < len(b) {
		if n := colorLen(b[i:]); n > 0 {
			i += n
			continue
		}
		out = append(out, b[i])
		i++
	}
	return out
}

func stripColorString(s string) string {
	if strings.IndexByte(s, esc) < 0 {
		return s
	}
	return string(stripColor([]byte(s)))
}

// colorLen returns the length of the color code at the start of b, or 0.
func colorLen(b []byte) int {
	if len(b) < 2 || b[0] != esc || b[1] != '[' {
		return 0
	}
	i := 2
	for i < len(b) && (isDigit(b[i]) || b[i] == ';' || b[i] == ':') {
		i++
	}
	if i < len(b) && isLetter(b[i]) {
		return i + 1
	}
	return 0
}

func isLetter(c byte) bool { return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' }
