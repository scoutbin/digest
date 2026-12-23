package redact

import (
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// shape lists the maskable value shapes in table order; ties between
// overlapping matches go to the lower value.
type shape uint8

const (
	shapeIP shape = iota
	shapeEmail
	shapePhone
	shapeIBAN
	shapeCard
	shapeAuth
	shapeJWT
	shapeUserinfo
	shapeToken
	shapeSecret
	shapePersonal
)

var placeholders = [...]string{
	shapeIP:       "<ip>",
	shapeEmail:    "<email>",
	shapePhone:    "<phone>",
	shapeIBAN:     "<iban>",
	shapeCard:     "<card>",
	shapeAuth:     "<auth>",
	shapeJWT:      "<jwt>",
	shapeUserinfo: "<userinfo>",
	shapeToken:    "<token>",
	shapeSecret:   "<secret>",
	shapePersonal: "<personal>",
}

var (
	uuid = regexp.MustCompile(`^[0-9A-Fa-f]{8}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{12}$`)
	slug = regexp.MustCompile(`^[a-z0-9]{1,16}(?:[-.][a-z0-9]{1,16})+$`)
	// className is narrow on purpose: a random token rarely alternates cases
	// like words and keeps its digits for the end.
	className = regexp.MustCompile(`^_?(?:[A-Z][a-z]+){2,}[0-9]{1,3}$`)
)

type match struct {
	start, end int
	shape      shape
	mask       string
}

// atFunc reports the end and mask of a match starting at s[i], or end <= i.
type atFunc func(s string, i int) (end int, mask string)

// spanning shapes may cross whitespace, so they are matched at any offset.
var spanning = []struct {
	shape shape
	at    atFunc
}{
	{shapePhone, phoneAt},
	{shapeIBAN, ibanAt},
	{shapeCard, cardAt},
	{shapeAuth, authAt},
}

func scan(s string) []match {
	ms := slices.Concat(scanIPv4(s), scanIPv6(s), scanEmail(s), scanJWT(s), scanUserinfo(s), scanToken(s))
	for _, sp := range spanning {
		for i := range s {
			if end, mask := sp.at(s, i); end > i {
				ms = append(ms, match{i, end, sp.shape, mask})
			}
		}
	}
	return ms
}

func isDigit(b byte) bool { return '0' <= b && b <= '9' }

func isUpper(b byte) bool { return 'A' <= b && b <= 'Z' }

func isLetter(b byte) bool { return isUpper(b) || 'a' <= b && b <= 'z' }

func isAlnum(b byte) bool { return isDigit(b) || isLetter(b) }

func isWord(r rune) bool { return r < utf8.RuneSelf && (r == '_' || isAlnum(byte(r))) }

func boundaryBefore(s string, i int) bool {
	r, _ := utf8.DecodeLastRuneInString(s[:i])
	return i == 0 || !isWord(r)
}

func boundaryAfter(s string, i int) bool {
	r, _ := utf8.DecodeRuneInString(s[i:])
	return i >= len(s) || !isWord(r)
}

// portEnd returns the end of a ":port" starting at s[i], or i when there is none.
func portEnd(s string, i int) int {
	if i >= len(s) || s[i] != ':' {
		return i
	}
	end := i + 1
	for end < len(s) && isDigit(s[end]) {
		end++
	}
	if port, err := strconv.Atoi(s[i+1 : end]); err != nil || port > 65535 || end-i-1 > 5 {
		return i
	}
	return end
}

func scanIPv4(s string) []match {
	var ms []match
	for i := 0; i < len(s); {
		if !isDigit(s[i]) {
			i++
			continue
		}
		j := i
		for j < len(s) && (isDigit(s[j]) || s[j] == '.') {
			j++
		}
		if m, ok := ipv4Run(s, i, j); ok {
			ms = append(ms, m)
		}
		i = j
	}
	return ms
}

func ipv4Run(s string, i, j int) (match, bool) {
	e := j
	for s[e-1] == '.' {
		e--
	}
	if e-i > 15 {
		return match{}, false
	}
	octets := strings.Split(s[i:e], ".")
	if len(octets) != 4 {
		return match{}, false
	}
	for _, o := range octets {
		if n, err := strconv.Atoi(o); err != nil || len(o) > 3 || n > 255 {
			return match{}, false
		}
	}
	end := portEnd(s, e)
	if !boundaryBefore(s, i) || !boundaryAfter(s, end) {
		return match{}, false
	}
	return match{i, end, shapeIP, octets[0] + ".*.*.*" + s[e:end]}, true
}

func isV6Char(b byte) bool {
	return isDigit(b) || 'a' <= b && b <= 'f' || 'A' <= b && b <= 'F' || b == ':' || b == '.'
}

func scanIPv6(s string) []match {
	var ms []match
	for i := 0; i < len(s); {
		if !isV6Char(s[i]) {
			i++
			continue
		}
		j := i
		for j < len(s) && isV6Char(s[j]) {
			j++
		}
		if j-i <= 45 {
			if m, ok := ipv6Run(s, i, j); ok {
				ms = append(ms, m)
			}
		}
		i = j
	}
	return ms
}

// ipv6Run tolerates one stray leading ':' or one trailing ':' or '.' from the surrounding prose.
func ipv6Run(s string, i, j int) (match, bool) {
	for _, trim := range [...][2]int{{0, 0}, {1, 0}, {0, 1}, {1, 1}} {
		a, b := i+trim[0], j-trim[1]
		if a >= b || trim[0] == 1 && s[i] != ':' || trim[1] == 1 && s[j-1] != ':' && s[j-1] != '.' {
			continue
		}
		if m, ok := ipv6Span(s, a, b, b == j); ok {
			return m, true
		}
	}
	return match{}, false
}

func ipv6Span(s string, a, b int, zoneAllowed bool) (match, bool) {
	end := b
	text := s[a:b]
	if zoneAllowed && end < len(s) && s[end] == '%' {
		z := end + 1
		for z < len(s) && (isAlnum(s[z]) || s[z] == '_' || s[z] == '-') {
			z++
		}
		if z > end+1 {
			text, end = s[a:z], z
		}
	}
	if strings.Count(text, ":") < 2 {
		return match{}, false
	}
	addr, err := netip.ParseAddr(text)
	if err != nil || !addr.Is6() {
		return match{}, false
	}
	start := a
	bracketed := a > 0 && s[a-1] == '[' && end < len(s) && s[end] == ']'
	port := ""
	if bracketed {
		start = a - 1
		end++
		if pe := portEnd(s, end); pe > end {
			port, end = s[end:pe], pe
		}
	}
	if !boundaryBefore(s, start) || !boundaryAfter(s, end) {
		return match{}, false
	}
	raw := addr.As16()
	mask := strconv.FormatUint(uint64(raw[0])<<8|uint64(raw[1]), 16) + strings.Repeat(":*", 7)
	if zone := addr.Zone(); zone != "" {
		mask += "%" + zone
	}
	if bracketed {
		mask = "[" + mask + "]" + port
	}
	return match{start, end, shapeIP, mask}, true
}

func isLocal(r rune) bool {
	if r >= 0x80 {
		return !unicode.IsSpace(r)
	}
	return isAlnum(byte(r)) || strings.ContainsRune("._%+-", r)
}

func isDomain(r rune) bool {
	if r >= 0x80 {
		return !unicode.IsSpace(r)
	}
	return isAlnum(byte(r)) || r == '.' || r == '-'
}

// spaceLen returns the byte length of the whitespace rune at s[i], or 0.
func spaceLen(s string, i int) int {
	if i >= len(s) {
		return 0
	}
	if r, n := utf8.DecodeRuneInString(s[i:]); unicode.IsSpace(r) {
		return n
	}
	return 0
}

// scriptOf returns the script of a letter, "" for ASCII digits and punctuation
// and for combining marks, which fit any script. ok is false for other
// non-ASCII runes such as CJK punctuation, which no email part contains.
func scriptOf(r rune) (script string, ok bool) {
	if r < utf8.RuneSelf {
		if isAlnum(byte(r)) && !isDigit(byte(r)) {
			return "Latin", true
		}
		return "", true
	}
	for name, table := range unicode.Scripts {
		if unicode.Is(table, r) {
			switch name {
			case "Common":
				return "", false
			case "Inherited":
				return "", true
			}
			return name, true
		}
	}
	return "", false
}

// scriptRun accepts runes of a single script, so text in another script glued
// to an email part, as in CJK prose written without spaces, is not absorbed.
type scriptRun struct{ script string }

func (run *scriptRun) accept(r rune) bool {
	script, ok := scriptOf(r)
	if script != "" && run.script == "" {
		run.script = script
	}
	return ok && (script == "" || script == run.script)
}

// splitTLD returns the end offset within domain of the TLD and the TLD, or -1.
// The TLD is the single-script run after a dot; when the last label does not
// form one, such as trailing text glued to the address, it backs off to the
// nearest earlier dot.
func splitTLD(domain string) (int, string) {
	for dot := len(domain) - 1; dot >= 1; dot-- {
		if domain[dot] != '.' {
			continue
		}
		var run scriptRun
		label := domain[dot+1:]
		n := strings.IndexFunc(label, func(r rune) bool { return r == '.' || !run.accept(r) })
		if n < 0 {
			n = len(label)
		}
		if isTLD(label[:n]) {
			return dot + 1 + n, label[:n]
		}
	}
	return -1, ""
}

func scanEmail(s string) []match {
	var ms []match
	for at := 0; at < len(s); at++ {
		if s[at] != '@' {
			continue
		}
		start := at
		var local scriptRun
		for start > 0 {
			r, n := utf8.DecodeLastRuneInString(s[:start])
			if !isLocal(r) || !local.accept(r) {
				break
			}
			start -= n
		}
		end := at + 1
		for end < len(s) {
			r, n := utf8.DecodeRuneInString(s[end:])
			if !isDomain(r) {
				break
			}
			end += n
		}
		for end > at+1 && (s[end-1] == '.' || s[end-1] == '-') {
			end--
		}
		domain := s[at+1 : end]
		tldEnd, tld := splitTLD(domain)
		if start == at || tldEnd < 0 {
			continue
		}
		ms = append(ms, match{start, at + 1 + tldEnd, shapeEmail, "***@***." + strings.ToLower(tld)})
	}
	return ms
}

func isTLD(s string) bool {
	if len(s) < 2 || isDigit(s[0]) || s[0] == '-' {
		return false
	}
	return !strings.ContainsFunc(s, func(r rune) bool { return r < 0x80 && !isAlnum(byte(r)) && r != '-' })
}

func phoneAt(s string, i int) (int, string) {
	if s[i] != '+' || !boundaryBefore(s, i) {
		return 0, ""
	}
	var digits [15]byte
	n, end := 0, 0
	for j := i + 1; j < len(s); {
		if isDigit(s[j]) {
			if n == len(digits) {
				return 0, ""
			}
			digits[n] = s[j]
			n++
			j++
			end = j
			continue
		}
		k := phoneGapEnd(s, j)
		if k == j || k >= len(s) || !isDigit(s[k]) {
			break
		}
		g := k
		for g < len(s) && isDigit(s[g]) {
			g++
		}
		if cardEnd, _ := cardAt(s, k); n+g-k > len(digits) || cardEnd > k {
			break
		}
		j = k
	}
	if n < 8 || !boundaryAfter(s, end) {
		return 0, ""
	}
	code := callingCode(digits[:n])
	if code == "" {
		return 0, ""
	}
	return end, "+" + code + "***"
}

// phoneGapEnd consumes the separator allowed between phone digits: optional ")", one whitespace rune or one of "-.", optional "(".
func phoneGapEnd(s string, j int) int {
	if s[j] == ')' {
		j++
	}
	if n := spaceLen(s, j); n > 0 {
		j += n
	} else if j < len(s) && (s[j] == '-' || s[j] == '.') {
		j++
	}
	if j < len(s) && s[j] == '(' {
		j++
	}
	return j
}

func ibanAt(s string, i int) (int, string) {
	if i+4 > len(s) || !isUpper(s[i]) || !isUpper(s[i+1]) || !isDigit(s[i+2]) || !isDigit(s[i+3]) || !boundaryBefore(s, i) {
		return 0, ""
	}
	var iban [34]byte
	n, best := 0, 0
	for pos := i; ; {
		g := pos
		for g < len(s) && isAlnum(s[g]) {
			g++
		}
		size := g - pos
		if n+size > len(iban) || n > 0 && size > 4 {
			break
		}
		n += copy(iban[n:], s[pos:g])
		if n >= 15 && ibanChecksum(iban[:n]) && boundaryAfter(s, g) {
			best = g
		}
		sep := spaceLen(s, g)
		if size != 4 || sep == 0 || g+sep >= len(s) || !isAlnum(s[g+sep]) {
			break
		}
		pos = g + sep
	}
	if best == 0 {
		return 0, ""
	}
	return best, s[i:i+2] + strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return r
		}
		return '*'
	}, s[i+2:best])
}

func ibanChecksum(iban []byte) bool {
	rem := 0
	for _, c := range slices.Concat(iban[4:], iban[:4]) {
		if isDigit(c) {
			rem = (rem*10 + int(c-'0')) % 97
		} else {
			rem = (rem*100 + int((c|0x20)-'a') + 10) % 97
		}
	}
	return rem == 1
}

func cardAt(s string, i int) (int, string) {
	if s[i] < '2' || s[i] > '6' || !boundaryBefore(s, i) {
		return 0, ""
	}
	var digits [19]byte
	n, best := 0, 0
	for j := i; j < len(s); {
		if c := s[j]; isDigit(c) {
			if n == len(digits) {
				break
			}
			digits[n] = c
			n++
			j++
			if n >= 13 && luhn(digits[:n]) && boundaryAfter(s, j) {
				best = j
			}
			continue
		}
		sep := spaceLen(s, j)
		if sep == 0 && s[j] == '-' {
			sep = 1
		}
		if sep == 0 || j+sep >= len(s) || !isDigit(s[j+sep]) {
			break
		}
		j += sep
	}
	if best == 0 {
		return 0, ""
	}
	return best, strings.Map(func(r rune) rune {
		if '0' <= r && r <= '9' {
			return '*'
		}
		return r
	}, s[i:best])
}

func luhn(digits []byte) bool {
	sum := 0
	for k, c := range slices.Backward(digits) {
		d := int(c - '0')
		if (len(digits)-k)%2 == 0 {
			if d *= 2; d > 9 {
				d -= 9
			}
		}
		sum += d
	}
	return sum%10 == 0
}

func authAt(s string, i int) (int, string) {
	if !boundaryBefore(s, i) {
		return 0, ""
	}
	scheme := 0
	switch {
	case hasPrefixFold(s[i:], "bearer"):
		scheme = len("bearer")
	case hasPrefixFold(s[i:], "basic"):
		scheme = len("basic")
	default:
		return 0, ""
	}
	start := len(s) - len(strings.TrimLeftFunc(s[i+scheme:], unicode.IsSpace))
	if start == i+scheme {
		return 0, ""
	}
	end := start
	for end < len(s) && (isAlnum(s[end]) || strings.IndexByte("-._~+/", s[end]) >= 0) {
		end++
	}
	for end < len(s) && s[end] == '=' {
		end++
	}
	for end > start && s[end-1] == '.' {
		end--
	}
	if end-start < 8 || strings.Trim(s[start:end], "abcdefghijklmnopqrstuvwxyz") == "" {
		return 0, ""
	}
	return end, s[i:start] + "***"
}

func hasPrefixFold(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}

func isJWTChar(b byte) bool { return isAlnum(b) || b == '_' || b == '-' || b == '.' }

func scanJWT(s string) []match {
	var ms []match
	for i := 0; i < len(s); {
		if !isJWTChar(s[i]) {
			i++
			continue
		}
		j := i
		for j < len(s) && isJWTChar(s[j]) {
			j++
		}
		end := j
		for end > i && s[end-1] == '.' {
			end--
		}
		if strings.HasPrefix(s[i:end], "eyJ") {
			if p := strings.Split(s[i:end], "."); len(p) == 3 && strings.HasPrefix(p[1], "eyJ") && p[2] != "" {
				ms = append(ms, match{i, end, shapeJWT, "eyJ***.***.***"})
			}
		}
		i = j
	}
	return ms
}

func scanUserinfo(s string) []match {
	var ms []match
	for from := 0; ; {
		sep := strings.Index(s[from:], "://")
		if sep < 0 {
			return ms
		}
		sep += from
		from = sep + 3
		start := sep
		for start > 0 && (isAlnum(s[start-1]) || strings.IndexByte("+.-", s[start-1]) >= 0) {
			start--
		}
		for start < sep && (!isAlnum(s[start]) || isDigit(s[start])) {
			start++
		}
		end := from
		for end < len(s) && s[end] > ' ' && strings.IndexByte(`/?#"'`, s[end]) < 0 {
			end++
		}
		authority := s[from:end]
		at := strings.LastIndexByte(authority, '@')
		if start == sep || at <= 0 {
			continue
		}
		mask := s[start:from] + "***"
		if strings.Contains(authority[:at], ":") {
			mask += ":***"
		}
		ms = append(ms, match{start, end, shapeUserinfo, mask + "@" + Text(authority[at+1:])})
	}
}

func isTokenChar(b byte) bool { return isAlnum(b) || strings.IndexByte("+/_-", b) >= 0 }

func scanToken(s string) []match {
	var ms []match
	for i := 0; i < len(s); {
		if !isTokenChar(s[i]) {
			i++
			continue
		}
		j := i
		for j < len(s) && isTokenChar(s[j]) {
			j++
		}
		end := j
		for end < j+2 && end < len(s) && s[end] == '=' {
			end++
		}
		if end < len(s) && isTokenChar(s[end]) {
			end = j
		}
		if end-i >= 20 && isOpaque(s[i:j]) {
			ms = append(ms, match{i, end, shapeToken, placeholders[shapeToken]})
		}
		i = end
	}
	return ms
}

// isOpaque requires letters and digits and excludes UUIDs, slugs and class
// names. A run containing '/' must also mix cases, so routes such as
// "api.example.com/v1/customers/42" are kept.
func isOpaque(run string) bool {
	if uuid.MatchString(run) || slug.MatchString(run) || IsClassName(run) {
		return false
	}
	var upper, lower, digit bool
	for i := range len(run) {
		switch c := run[i]; {
		case isDigit(c):
			digit = true
		case isUpper(c):
			upper = true
		case isAlnum(c):
			lower = true
		}
	}
	if !digit || !upper && !lower {
		return false
	}
	return !strings.Contains(run, "/") || upper && lower
}

func userinfoPlaceholder(span string) string {
	scheme, authority, _ := strings.Cut(span, "://")
	at := strings.LastIndexByte(authority, '@')
	return scheme + "://" + placeholders[shapeUserinfo] + "@" + Placeholders(authority[at+1:])
}
