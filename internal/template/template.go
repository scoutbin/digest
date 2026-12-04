// Package template builds the group template of a message.
package template

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/scoutbin/digest/internal/redact"
)

const maxLen = 1024

const (
	lead     = `"'(<`
	trail    = `.,;:!?"')>`
	brackets = `[{`
	closing  = `]}`
)

var (
	quoted = regexp.MustCompile(`(^|[\s=(\[{:,]|=>)("(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*')`)
	num    = regexp.MustCompile(`^[+-]?(?:0[xX][0-9a-fA-F]+|\d+(?:\.\d+)?)(?:[A-Za-z]{1,3}|%)?$`)
	uuid   = regexp.MustCompile(`^[0-9a-fA-F]{8}(?:-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)
	pieces = regexp.MustCompile(`[^/?&#=]+`)
	// quotedKey matches a quoted word followed by a key separator.
	quotedKey = regexp.MustCompile(`^(?:"[\w.-]+"|'[\w.-]+')[\t\n\v\f\r \x{85}\p{Z}]*[=:]`)
)

// Build replaces the variable parts of message with placeholders. Quoted
// spans other than keys, IP addresses and UUIDs go first, then sensitive spans
// become their kind placeholder. Numbers and ids come last and apply per path segment, so
// the earlier placeholders are never rewritten.
func Build(message string) string {
	s := redact.Bound(message, build)
	if len(s) > maxLen {
		n := maxLen
		for !utf8.RuneStart(s[n]) {
			n--
		}
		// Clone so the template does not pin the whole message.
		s = strings.Clone(s[:n])
	}
	return s
}

func build(message string) string {
	s := maskQuoted(message)
	s = redact.Placeholders(rewrite(s, addressWord))
	return rewrite(s, placeholderWord)
}

// maskQuoted replaces quoted spans with <str>. A quoted key stays, because
// redact.Placeholders needs its name to find the value it guards.
func maskQuoted(s string) string {
	var b strings.Builder
	pos := 0
	for _, loc := range quoted.FindAllStringSubmatchIndex(s, -1) {
		if quotedKey.MatchString(s[loc[4]:]) {
			continue
		}
		b.WriteString(s[pos:loc[4]])
		b.WriteString("<str>")
		pos = loc[1]
	}
	b.WriteString(s[pos:])
	return b.String()
}

func rewrite(s string, word func(string) string) string {
	toks := strings.Fields(s)
	for i, t := range toks {
		toks[i] = word(t)
	}
	return strings.Join(toks, " ")
}

func trim(w, lead, trail string) (pre, core, post string) {
	core = strings.TrimLeft(w, lead)
	pre = w[:len(w)-len(core)]
	core = strings.TrimRight(core, trail)
	return pre, core, w[len(pre)+len(core):]
}

// addressWord replaces the IP addresses and UUIDs among the path segments of w.
func addressWord(w string) string {
	return pieces.ReplaceAllStringFunc(w, addressPiece)
}

// addressPiece tries the piece with its brackets kept first, so [::1]:443
// stays whole.
func addressPiece(w string) string {
	for _, set := range [][2]string{{lead, trail}, {lead + brackets, trail + closing}} {
		if pre, core, post := trim(w, set[0], set[1]); redact.IsIP(core) {
			return pre + "<ip>" + post
		} else if uuid.MatchString(core) {
			return pre + "<id>" + post
		}
	}
	return w
}

func placeholderWord(w string) string {
	pre, core, post := trim(w, lead+brackets, trail+closing)
	return pre + pieces.ReplaceAllStringFunc(core, placeholderPiece) + post
}

func placeholderPiece(p string) string {
	switch {
	case num.MatchString(p):
		return "<num>"
	case isID(p):
		return "<id>"
	}
	return p
}

func isID(s string) bool {
	if len(s) < 8 {
		return false
	}
	var letter, digit bool
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case '0' <= c && c <= '9':
			digit = true
		case 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z':
			letter = true
		case strings.IndexByte("_.-+", c) < 0:
			return false
		}
	}
	return letter && digit
}
