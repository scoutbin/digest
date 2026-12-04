package template_test

import (
	"strings"
	"testing"

	"github.com/scoutbin/digest/internal/redact"
	"github.com/scoutbin/digest/internal/template"
	"github.com/scoutbin/digest/test/internal/straddle"
)

func TestBuildNeverShowsPartOfASecret(t *testing.T) {
	for _, secret := range straddle.Secrets {
		for _, k := range straddle.Offsets(len(secret.Value)) {
			got := template.Build(straddle.Input(redact.Window-k, secret.Value))
			if straddle.Leaks(got, secret.Value, 5) {
				t.Fatalf("%s: secret starting %d bytes before the window end leaked: %q", secret.Name, k, got)
			}
		}
	}
}

func TestBuildLongMessages(t *testing.T) {
	head := strings.Repeat("request failed ", 2*redact.Window/15)
	testcases := []struct {
		name       string
		a, b       string
		wantSame   bool
		wantPrefix string
	}{
		{"differ only past the window", head + "alpha", head + "beta", true, "request failed request failed"},
		{"differ at the start", "alpha " + head, "beta " + head, false, ""},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			a, b := template.Build(tc.a), template.Build(tc.b)
			if (a == b) != tc.wantSame {
				t.Errorf("same = %v, want %v", a == b, tc.wantSame)
			}
			if !strings.HasPrefix(a, tc.wantPrefix) || len(a) > 1024 {
				t.Errorf("template %q (%d bytes)", a[:min(len(a), 40)], len(a))
			}
		})
	}
}
