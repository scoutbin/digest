package redact

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/scoutbin/digest/internal/record"
)

// space is the class of runes unicode.IsSpace accepts. RE2 \s is ASCII-only and omits \v.
const space = `[\t\n\v\f\r \x{85}\p{Z}]*`

// pairKey finds the key of a key=value or key: value pair, optionally quoted.
// Separators may repeat, each run optionally followed by an arrow.
var pairKey = regexp.MustCompile(`\\*["']?([\w.-]+)\\*["']?` + space + `(?:[=:]+` + space + `>?` + space + `)+`)

// Field masks the value of one record field.
func Field(key string, kind record.Kind, value string) string {
	if value == "" || kind != record.KindString && kind != record.KindNumber {
		return value
	}
	class := classify(key)
	if class == keyNone {
		return Bound(value, Text)
	}
	w, _ := window(value)
	return sensitive(class, w).mask
}

// Window is the most input bytes Bound masks.
const Window = 4096

// guard is how much of the masked tail Bound drops. A secret made of several
// words and shorter than guard that crosses the end of the window can leave a
// fragment there that no shape recognises.
const guard = 256

// Bound applies mask to s, bounding the work for long input. Input longer than
// Window is cut back to the last whitespace before it, so a word crossing the
// cut is dropped whole instead of masked as a fragment, and the end of the
// masked output is dropped too. A single word longer than Window yields "".
func Bound(s string, mask func(string) string) string {
	w, cut := window(s)
	out := mask(w)
	if !cut {
		return out
	}
	if len(out) <= guard {
		return ""
	}
	end := len(out) - guard
	for !utf8.RuneStart(out[end]) {
		end--
	}
	return out[:end]
}

func window(s string) (string, bool) {
	if len(s) <= Window {
		return s, false
	}
	end := Window
	for !utf8.RuneStart(s[end]) {
		end--
	}
	return s[:max(strings.LastIndexFunc(s[:end], unicode.IsSpace), 0)], true
}

// sensitive masks the whole value of a sensitive key.
func sensitive(class keyClass, value string) match {
	if class >= keyCredential {
		if m, ok := whole(value, shapeAuth, shapeJWT); ok {
			return m
		}
		if class == keyAuthorization && isScheme(value[:wordEnd(value)]) {
			if end := schemeEnd(value); end > 0 {
				return match{shape: shapeAuth, mask: value[:end] + "***"}
			}
		}
		return match{shape: shapeSecret, mask: placeholders[shapeSecret]}
	}
	if m, ok := whole(value, shapeIP, shapeEmail, shapePhone, shapeIBAN, shapeCard); ok {
		return m
	}
	return match{shape: shapePersonal, mask: placeholders[shapePersonal]}
}

var knownSchemes = wordSet("basic bearer digest token negotiate ntlm oauth hoba mutual scram-sha-1 scram-sha-256 vapid dpop aws4-hmac-sha256 apikey")

// wordEnd returns the offset where the first whitespace-delimited word of s ends.
func wordEnd(s string) int {
	if n := strings.IndexFunc(s, unicode.IsSpace); n >= 0 {
		return n
	}
	return len(s)
}

// isScheme reports whether the first word of an authorization value is an HTTP
// auth scheme: a known one, or a short word of ASCII letters. Anything else is
// the credential itself.
func isScheme(word string) bool {
	if _, ok := knownSchemes[strings.ToLower(word)]; ok {
		return true
	}
	return word != "" && len(word) <= 20 && !strings.ContainsFunc(word, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z')
	})
}

// schemeEnd returns the offset where the credentials of an authorization value
// start, or 0 when the value is a single word.
func schemeEnd(value string) int {
	scheme := wordEnd(value)
	if scheme == len(value) {
		return 0
	}
	rest := strings.TrimLeftFunc(value[scheme:], unicode.IsSpace)
	if rest == "" {
		return 0
	}
	return len(value) - len(rest)
}

// Text masks free text: sensitive key=value pairs first, then every span
// matching a shape, the longest span winning.
func Text(s string) string {
	return rewrite(s, func(m match) string { return m.mask })
}

// Placeholders is Text with each masked span replaced by its kind placeholder,
// such as <email>. A URL keeps its scheme and host around <userinfo>.
func Placeholders(s string) string {
	return rewrite(s, func(m match) string {
		if m.shape == shapeUserinfo {
			return userinfoPlaceholder(s[m.start:m.end])
		}
		return placeholders[m.shape]
	})
}

func rewrite(s string, render func(match) string) string {
	picked := keyed(s)
	taken := make([]bool, len(s))
	claim := func(m match) {
		for i := m.start; i < m.end; i++ {
			taken[i] = true
		}
	}
	for _, m := range picked {
		claim(m)
	}
	found := scan(s)
	slices.SortFunc(found, func(a, b match) int {
		return cmp.Or(cmp.Compare(b.end-b.start, a.end-a.start), cmp.Compare(a.shape, b.shape), cmp.Compare(a.start, b.start))
	})
	for _, m := range found {
		if !slices.Contains(taken[m.start:m.end], true) {
			picked = append(picked, m)
			claim(m)
		}
	}
	if len(picked) == 0 {
		return s
	}
	slices.SortFunc(picked, func(a, b match) int { return cmp.Compare(a.start, b.start) })
	var b strings.Builder
	pos := 0
	for _, m := range picked {
		b.WriteString(s[pos:m.start])
		b.WriteString(render(m))
		pos = m.end
	}
	b.WriteString(s[pos:])
	return b.String()
}

// IsIP reports whether s as a whole is one IPv4 or IPv6 address, with its optional port.
func IsIP(s string) bool {
	spans := func(m match) bool { return m.start == 0 && m.end == len(s) }
	return slices.ContainsFunc(scanIPv4(s), spans) || slices.ContainsFunc(scanIPv6(s), spans)
}

// IsClassName reports whether s is a CamelCase class name that ends in a digit.
func IsClassName(s string) bool { return className.MatchString(s) }

// whole returns the match of the first listed shape that spans all of s.
func whole(s string, shapes ...shape) (match, bool) {
	var best *match
	found := scan(s)
	for i, m := range found {
		if m.start == 0 && m.end == len(s) && slices.Contains(shapes, m.shape) && (best == nil || m.shape < best.shape) {
			best = &found[i]
		}
	}
	if best == nil {
		return match{}, false
	}
	return *best, true
}

// keyed masks the values of sensitive keys found in s. Matches do not overlap.
func keyed(s string) []match {
	if !strings.ContainsAny(s, "=:") {
		return nil
	}
	var ms []match
	var open [len(openers)]int
	consumed, folded := 0, 0
	queried := false
	for _, loc := range pairKey.FindAllStringSubmatchIndex(s, -1) {
		if loc[0] < consumed {
			continue
		}
		key := bindStart(s, loc[2], loc[3])
		class := classify(s[key:loc[3]])
		if class == keyNone {
			continue
		}
		open, queried, folded = unmatched(open, s[folded:key]), inQuery(queried, s[folded:key]), key
		query := key > 0 && (s[key-1] == '?' || s[key-1] == '&' && queried)
		from := len(s) - len(strings.TrimLeftFunc(s[loc[1]:], unicode.IsSpace))
		start, end := valueSpan(s, open, from, query, class)
		if start >= end {
			continue
		}
		m := sensitive(class, s[start:end])
		m.start, m.end = start, end
		ms = append(ms, m)
		consumed = end
	}
	return ms
}

// quotedSpan returns the inside of the quoted string opening at s[from]. The
// quote may be escaped by n backslashes, as in JSON embedded in a string. Each
// further layer of escaping doubles the backslashes before a quote, so a
// quote closes the string only when its run of backslashes is n modulo 2(n+1).
func quotedSpan(s string, from int) (int, int, bool) {
	n := len(s[from:]) - len(strings.TrimLeft(s[from:], `\`))
	open := from + n
	if open >= len(s) || s[open] != '"' && s[open] != '\'' {
		return 0, 0, false
	}
	run := 0
	for i := open + 1; i < len(s); i++ {
		switch {
		case s[i] == '\\':
			run++
		case s[i] == s[open] && run%(2*(n+1)) == n:
			return open + 1, i - n, true
		default:
			run = 0
		}
	}
	return 0, 0, false
}

// valueSpan returns the value starting at s[from] under a key with the open
// brackets before it: the inside of a quoted string, otherwise the
// whitespace-delimited token cut before a next pair or a closing bracket and
// stripped of trailing delimiters, then extended over any spanning shape that
// starts there. An authorization value
// outside a query also takes the next word, its credentials, unless its first
// word is the credential itself.
func valueSpan(s string, open [len(openers)]int, from int, query bool, class keyClass) (int, int) {
	if from >= len(s) {
		return 0, 0
	}
	// Go prints a header as a list, Authorization:[Bearer token], so the
	// scheme sits behind the bracket, which then counts as open for the value.
	if class == keyAuthorization && !query && s[from] == '[' && from+1 < len(s) {
		from++
		open[strings.IndexByte(openers, '[')]++
	}
	if start, end, ok := quotedSpan(s, from); ok {
		return start, end
	}
	end := trimDelimiters(s, &open, from, valueEnd(s, from, query))
	if class == keyAuthorization && !isScheme(s[from:end]) {
		return from, end
	}
	if class == keyAuthorization && !query {
		if next := len(s) - len(strings.TrimLeftFunc(s[end:], unicode.IsSpace)); next > end && next < len(s) {
			end = len(s)
			if n := strings.IndexFunc(s[next:], unicode.IsSpace); n >= 0 {
				end = next + n
			}
			end = trimDelimiters(s, &open, from, end)
		}
	}
	for _, sp := range spanning {
		if e, _ := sp.at(s, from); e > end {
			end = e
		}
	}
	return from, end
}

// valueEnd returns where the unquoted value at s[from] ends: at whitespace,
// at a '"', '&' or '#' in a query, or earlier at a ',', ';' or '&' directly
// followed by another pair. A value with a '=' or ':' before that point is
// nested, as in a cookie or padded base64, and is not cut.
func valueEnd(s string, from int, query bool) int {
	nested := false
	for i := from; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case endsValue(r, query):
			return i
		case r == '=' || r == ':':
			nested = true
		case !nested && (r == ',' || r == ';' || r == '&') && startsWithPair(s[i+1:], query):
			return i
		}
		i += size
	}
	return len(s)
}

func endsValue(r rune, query bool) bool {
	return unicode.IsSpace(r) || query && (r == '&' || r == '#' || r == '"')
}

// startsWithPair reports whether s starts with a key of word characters, '.'
// or '-', then '=' or ':' and at least one more character of the value.
func startsWithPair(s string, query bool) bool {
	k := 0
	for k < len(s) && (isAlnum(s[k]) || strings.IndexByte("_.-", s[k]) >= 0) {
		k++
	}
	if k == 0 || k+1 >= len(s) || s[k] != '=' && s[k] != ':' {
		return false
	}
	r, _ := utf8.DecodeRuneInString(s[k+1:])
	return !endsValue(r, query)
}

// trimDelimiters returns end moved back over the delimiters that close the
// value s[from:end]: unbalanced closers (see closerEnd) and any run of
// quotes, ',', ';' and ':'. Backslashes escaping a quote that follows the
// value go with it. Two rounds cover a closer between quotes, and a value
// that still ends in a delimiter after that is masked with it.
func trimDelimiters(s string, open *[len(openers)]int, from, end int) int {
	for range 2 {
		end = closerEnd(s, open, from, end)
		end = from + len(strings.TrimRight(s[from:end], `"',;:`))
		if end < len(s) && s[end] == '"' {
			end = from + len(strings.TrimRight(s[from:end], `\`))
		}
	}
	return end
}

const openers, closers = "([{", ")]}"

// closerEnd returns end moved back over the trailing closers of the value
// s[from:end] that are unbalanced within it and close one of the brackets
// open before its key. A ',' or ';' after those closers is left out with them.
func closerEnd(s string, open *[len(openers)]int, from, end int) int {
	closed := from + len(strings.TrimRight(s[from:end], ",;"))
	if closed == from || strings.IndexByte(closers, s[closed-1]) < 0 {
		return end
	}
	var surplus [len(openers)]int
	for i := from; i < closed; i++ {
		if k := strings.IndexByte(openers, s[i]); k >= 0 {
			surplus[k]--
		} else if k := strings.IndexByte(closers, s[i]); k >= 0 {
			surplus[k]++
		}
	}
	cut := closed
	for cut > from {
		k := strings.IndexByte(closers, s[cut-1])
		if k < 0 || open[k] == 0 || surplus[k] <= 0 {
			break
		}
		open[k]--
		surplus[k]--
		cut--
	}
	if cut == closed {
		return end
	}
	return cut
}

// inQuery reports whether the whitespace-delimited token at the end of s
// contains a '?', given whether the token before s did.
func inQuery(queried bool, s string) bool {
	for _, r := range s {
		switch {
		case unicode.IsSpace(r):
			queried = false
		case r == '?':
			queried = true
		}
	}
	return queried
}

// unmatched counts the brackets of each kind left open after s, given depth
// open before it.
func unmatched(depth [len(openers)]int, s string) [len(openers)]int {
	for i := 0; i < len(s); i++ {
		if k := strings.IndexByte(openers, s[i]); k >= 0 {
			depth[k]++
		} else if k := strings.IndexByte(closers, s[i]); k >= 0 && depth[k] > 0 {
			depth[k]--
		}
	}
	return depth
}
