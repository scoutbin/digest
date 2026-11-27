//go:build !race

package redact_test

import (
	"strings"
	"testing"
	"time"

	"github.com/scoutbin/digest/internal/redact"
)

const maxLine = 1 << 20

func TestLongLineIsLinear(t *testing.T) {
	const bound = 15 * time.Second
	testcases := []struct{ name, line string }{
		{"pairs in one token", "ERROR " + strings.Repeat("pw=a,", maxLine/5)},
		{"values ending in a closer", "(" + strings.Repeat("pw=a) ", maxLine/6)},
		{"value ending in a closer run", strings.Repeat("(", maxLine/2) + " pw=a" + strings.Repeat(")", maxLine/2)},
	}
	funcs := []struct {
		name string
		mask func(string) string
	}{
		{"text", redact.Text},
		{"placeholders", redact.Placeholders},
	}
	for _, tc := range testcases {
		for _, f := range funcs {
			t.Run(tc.name+"/"+f.name, func(t *testing.T) {
				start := time.Now()
				f.mask(tc.line)
				if elapsed := time.Since(start); elapsed > bound {
					t.Fatalf("masking a %d byte line took %v, want under %v", len(tc.line), elapsed, bound)
				}
			})
		}
	}
}

func BenchmarkText(b *testing.B) {
	testcases := []struct{ name, line string }{
		{"pairs", `login failed user=jane@example.com password=hunter2 api_key=tok_4eC39HqLyjWDarjtT1zdp7dc from 10.0.4.17:8080`},
		{"pairs in one token", `GET /cb?code=abc123&state=xyz&token=9f8e7d6c5b4a&session=s1,user_id=42;pw=hunter2 200`},
		{"bracketed pairs", `retry (password=hunter2) [token: abc123] {auth=Bearer 9f8e7d6c5b4a3210} after 3 attempts`},
		{"authorization", `request headers Authorization: Bearer 9f8e7d6c5b4a3210 Cookie: session=abc123; theme=dark`},
	}
	for _, tc := range testcases {
		b.Run(tc.name, func(b *testing.B) {
			b.SetBytes(int64(len(tc.line)))
			for range b.N {
				redact.Text(tc.line)
			}
		})
	}
}
