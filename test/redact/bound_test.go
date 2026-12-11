package redact_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/scoutbin/digest/internal/record"
	"github.com/scoutbin/digest/internal/redact"
	"github.com/scoutbin/digest/test/internal/straddle"
)

func TestBoundKeepsShortInputWhole(t *testing.T) {
	in := "from 10.0.4.17 token=" + jwt
	if got, want := redact.Bound(in, redact.Text), redact.Text(in); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestBoundWork(t *testing.T) {
	testcases := []struct {
		name string
		in   string
		max  int
	}{
		{"words", strings.Repeat("alpha beta ", redact.Window), redact.Window},
		{"multibyte words", strings.Repeat("é ", redact.Window), redact.Window},
		{"one word", strings.Repeat("a", 10*redact.Window), 0},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			var seen int
			got := redact.Bound(tc.in, func(s string) string {
				seen = len(s)
				return s
			})
			if seen > redact.Window {
				t.Errorf("masked %d bytes, want at most %d", seen, redact.Window)
			}
			if len(got) > tc.max {
				t.Errorf("returned %d bytes, want at most %d", len(got), tc.max)
			}
			if !utf8.ValidString(got) {
				t.Errorf("returned invalid UTF-8")
			}
		})
	}
}

func TestBoundNeverShowsPartOfASecret(t *testing.T) {
	for _, secret := range straddle.Secrets {
		for _, k := range straddle.Offsets(len(secret.Value)) {
			in := straddle.Input(redact.Window-k, secret.Value)
			for _, f := range []struct {
				name string
				out  string
			}{
				{"text", redact.Bound(in, redact.Text)},
				{"field", redact.Field("note", record.KindString, in)},
			} {
				if straddle.Leaks(f.out, secret.Value, 5) {
					t.Fatalf("%s/%s: secret starting %d bytes before the window end leaked: %q", secret.Name, f.name, k, f.out)
				}
			}
		}
	}
}

func TestFieldUnderSensitiveKeyIsMaskedWhenLong(t *testing.T) {
	long := strings.Repeat("hunter2 ", 10*redact.Window)
	if got := redact.Field("password", record.KindString, long); got != "<secret>" {
		t.Errorf("got %q", got)
	}
}
