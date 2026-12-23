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
	if strings.IndexByte(s, '"') < 0 && strings.IndexByte(s, '\'') < 0 {
		return s
	}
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
	return mapPieces(w, "/?&#=", addressPiece)
}

// addressPiece tries the piece with its brackets kept first, so [::1]:443
// stays whole.
func addressPiece(w string) string {
	for _, set := range [][2]string{{lead, trail}, {lead + brackets, trail + closing}} {
		if pre, core, post := trim(w, set[0], set[1]); redact.IsIP(core) {
			return pre + "<ip>" + post
		} else if isUUID(core) {
			return pre + "<id>" + post
		}
	}
	return w
}

func placeholderWord(w string) string {
	pre, core, post := trim(w, lead+brackets, trail+closing)
	return pre + mapPieces(core, "/?&#=:", placeholderPiece) + post
}

func placeholderPiece(p string) string {
	switch {
	case isHexID(p):
		return "<id>"
	case isNum(p):
		return "<num>"
	case isID(p):
		return "<id>"
	}
	return p
}

// isHexID matches 8+ hex characters mixing digits and letters, such as a
// short commit or batch id that isNum would read as a number with a unit.
func isHexID(s string) bool {
	if len(s) < 8 {
		return false
	}
	var letter, digit bool
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case isDigit(c):
			digit = true
		case isHex(c):
			letter = true
		default:
			return false
		}
	}
	return letter && digit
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
	return letter && digit && !isClassPath(s)
}

// isClassPath reports a class name that ends in a digit, alone or after a
// namespace without digits.
func isClassPath(s string) bool {
	dot := strings.LastIndexByte(s, '.')
	return !strings.ContainsAny(s[:dot+1], "0123456789") && redact.IsClassName(s[dot+1:])
}

// mapPieces applies f to each maximal run of s between the separators in seps.
// It allocates only when f changes a piece.
func mapPieces(s, seps string, f func(string) string) string {
	var b strings.Builder
	changed := false
	start, last := 0, 0
	emit := func(end int) {
		if start == end {
			return
		}
		p := s[start:end]
		r := f(p)
		if r == p {
			return
		}
		changed = true
		b.WriteString(s[last:start])
		b.WriteString(r)
		last = end
	}
	for i := 0; i < len(s); i++ {
		if strings.IndexByte(seps, s[i]) >= 0 {
			emit(i)
			start = i + 1
		}
	}
	emit(len(s))
	if !changed {
		return s
	}
	b.WriteString(s[last:])
	return b.String()
}

func isHex(c byte) bool {
	return '0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F'
}

func isUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if s[i] != '-' {
				return false
			}
		} else if !isHex(s[i]) {
			return false
		}
	}
	return true
}

func isDigit(c byte) bool { return '0' <= c && c <= '9' }

func isLetter(c byte) bool { return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' }

// isNumSuffix reports whether s is empty, a percent sign or one to three letters.
func isNumSuffix(s string) bool {
	if s == "" || s == "%" {
		return true
	}
	if len(s) > 3 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !isLetter(s[i]) {
			return false
		}
	}
	return true
}

// isNum matches a signed decimal or 0x hex number with an optional unit suffix.
func isNum(s string) bool {
	if s != "" && (s[0] == '+' || s[0] == '-') {
		s = s[1:]
	}
	i := 0
	for i < len(s) && isDigit(s[i]) {
		i++
	}
	if i == 0 {
		return false
	}
	if j := i + 1; j < len(s) && s[i] == '.' {
		for j < len(s) && isDigit(s[j]) {
			j++
		}
		if j > i+1 && isNumSuffix(s[j:]) {
			return true
		}
	} else if isNumSuffix(s[i:]) {
		return true
	}
	if len(s) < 3 || s[0] != '0' || s[1] != 'x' && s[1] != 'X' {
		return false
	}
	for k := 3; k <= len(s) && isHex(s[k-1]); k++ {
		if isNumSuffix(s[k:]) {
			return true
		}
	}
	return false
}
