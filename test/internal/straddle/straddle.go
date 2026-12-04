// Package straddle builds inputs whose secret crosses a byte offset.
package straddle

import (
	"strings"

	"github.com/scoutbin/digest/internal/redact"
)

// Secrets are the values that must never leak, in whole or in part.
var Secrets = []struct{ Name, Value string }{
	{"jwt", "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.c2lnbmF0dXJlc2lnbmF0dXJl"},
	{"long jwt", "eyJ" + strings.Repeat("hbGciOiJI", 150) + ".eyJ" + strings.Repeat("zdWIiOiIx", 150) + "." + strings.Repeat("c2lnbmF0", 150)},
	{"aws secret key", "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"},
	{"card", "4111 1111 1111 1111"},
	{"iban", "NL91 ABNA 0417 1643 00"},
	{"userinfo", "https://deploy:hunter2horse@db.internal/app"},
	{"keyed value", "password=hunter2horsebatterystaple" + strings.Repeat("x", 6000)},
}

// Offsets are the distances before a cut at which a secret of length n starts,
// about sixty of them spread over its length.
func Offsets(n int) []int {
	var ks []int
	for k, n := 1, min(n, redact.Window); k < n; k += n/60 + 1 {
		ks = append(ks, k)
	}
	return ks
}

// Filler is a run of whitespace-separated opaque tokens, which the redactor
// collapses to a short placeholder each.
var Filler = strings.Repeat(strings.Repeat("Ab1", 130)+" ", 40)

// Input is filler up to offset bytes, then the secret, then a short tail. The
// secret starts offset bytes in, so it crosses a cut at any later byte.
func Input(offset int, secret string) string {
	prefix := Filler[:offset]
	if i := strings.LastIndexByte(prefix, ' '); i >= 0 {
		prefix = prefix[:i+1] + strings.Repeat(" ", len(prefix)-i-1)
	}
	return prefix + secret + " tail"
}

// Leaks reports whether out holds the first n bytes of secret.
func Leaks(out, secret string, n int) bool {
	return strings.Contains(out, secret[:n])
}
