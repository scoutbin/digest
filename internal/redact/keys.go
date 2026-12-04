package redact

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

type keyClass uint8

const (
	keyNone keyClass = iota
	keyPersonal
	keyCredential
	keyAuthorization
)

var credentialWords = wordSet("password passwords passphrase passwd pwd pw pass secret token auth authorization cookie session key apikey credential credentials signature private bearer jwt otp cvv ssn")

var personalWords = wordSet("iban phone phonenumber tel telephone msisdn mobile email mail address street postcode postal zip zipcode birth birthdate dob passport card")

// Single-word compounds such as accesstoken or PHPSESSID have no boundary to
// split on. Only fragments absent from ordinary words match inside a word
// (key would hit keyboard, pass would hit bypass); token and secret match only
// at its end, so tokens, tokenizer and secretary stay visible.
var credentialFragments = []string{"password", "passwd", "passphrase", "sessionid", "sessid", "apikey", "privatekey", "secretkey"}

var credentialSuffixes = []string{"token", "secret"}

func isCredentialCompound(w string) bool {
	return slices.ContainsFunc(credentialFragments, func(f string) bool { return strings.Contains(w, f) }) ||
		slices.ContainsFunc(credentialSuffixes, func(f string) bool { return strings.HasSuffix(w, f) })
}

func wordSet(list string) map[string]struct{} {
	set := map[string]struct{}{}
	for _, w := range strings.Fields(list) {
		set[w] = struct{}{}
	}
	return set
}

func classify(key string) keyClass {
	// An anonymous bind has no name to classify by, and its value is usually user data.
	if isBind(key) {
		return keyPersonal
	}
	class := keyNone
	for _, w := range splitKey(key) {
		w = strings.ToLower(w)
		if w == "authorization" {
			return keyAuthorization
		}
		if _, ok := credentialWords[w]; ok || isCredentialCompound(w) {
			class = keyCredential
		} else if _, ok := personalWords[w]; ok && class == keyNone {
			class = keyPersonal
		}
	}
	return class
}

const bindSigils = "@$:?"

// isBind reports whether key is an anonymous bind parameter such as @p0, $1
// or :B1: a sigil, then a name that, ignoring underscores, is at most one
// ASCII letter followed by digits.
func isBind(key string) bool {
	if len(key) < 2 || strings.IndexByte(bindSigils, key[0]) < 0 {
		return false
	}
	name := strings.ReplaceAll(key[1:], "_", "")
	if name != "" && isLetter(name[0]) {
		name = name[1:]
	}
	return name != "" && strings.Trim(name, "0123456789") == ""
}

// bindStart returns the start of the key s[start:end], extended over a bind
// sigil at s[start-1] when the result is a bind parameter. The sigil counts only at
// the start of s or after whitespace or an opener or separator, so times,
// IPv6 addresses, emails and URL paths are not taken for bind parameters.
func bindStart(s string, start, end int) int {
	sigil := start - 1
	if sigil < 0 || !isBind(s[sigil:end]) {
		return start
	}
	r, _ := utf8.DecodeLastRuneInString(s[:sigil])
	if sigil > 0 && !unicode.IsSpace(r) && !strings.ContainsRune(`([{,;"'`, r) {
		return start
	}
	return sigil
}

func splitKey(key string) []string {
	var words []string
	runes := []rune(key)
	start := 0
	for i, r := range runes {
		switch {
		case r == '_' || r == '-' || r == '.' || unicode.IsSpace(r):
			if i > start {
				words = append(words, string(runes[start:i]))
			}
			start = i + 1
		case i > start && (unicode.IsDigit(r) && unicode.IsLetter(runes[i-1]) || unicode.IsLetter(r) && unicode.IsDigit(runes[i-1]) ||
			unicode.IsUpper(r) && (unicode.IsLower(runes[i-1]) ||
				unicode.IsUpper(runes[i-1]) && i+1 < len(runes) && unicode.IsLower(runes[i+1]))):
			words = append(words, string(runes[start:i]))
			start = i
		}
	}
	if start < len(runes) {
		words = append(words, string(runes[start:]))
	}
	return words
}
