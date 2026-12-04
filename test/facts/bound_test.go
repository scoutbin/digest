package facts_test

import (
	"strings"
	"testing"

	"github.com/scoutbin/digest/internal/redact"
	"github.com/scoutbin/digest/test/internal/straddle"
)

func TestLongRecords(t *testing.T) {
	words := strings.Repeat("request failed ", 2*redact.Window/15)
	testcases := []struct {
		name       string
		lines      []string
		wantGroups int
		wantSample string
	}{
		{
			"messages differing past the window group",
			[]string{"ERROR " + words + "a", "ERROR " + words + "b"},
			1, strings.Repeat("request failed ", 13) + "re...",
		},
		{
			"long field value is cut",
			[]string{`level=error msg=m pad="` + strings.Repeat("word ", 10*redact.Window) + `"`},
			1, `m pad="` + strings.Repeat("word ", 38) + "...",
		},
		{
			"one word longer than the window leaves an empty value",
			[]string{"level=error msg=m pad=" + strings.Repeat("a", 10*redact.Window)},
			1, `m pad=""`,
		},
		{
			"fields past the sample are not needed",
			[]string{"level=error msg=" + strings.Repeat("x", 300) + " a=1 b=2"},
			1, strings.Repeat("x", 197) + "...",
		},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := aggregate(t, source{"-", strings.Join(tc.lines, "\n")})
			if len(got.Groups) != tc.wantGroups {
				t.Fatalf("got %d groups, want %d", len(got.Groups), tc.wantGroups)
			}
			if s := got.Groups[0].Sample; s != tc.wantSample {
				t.Errorf("sample %q, want %q", s, tc.wantSample)
			}
		})
	}
}

func TestSampleNeverShowsPartOfASecret(t *testing.T) {
	for _, secret := range straddle.Secrets {
		for _, k := range straddle.Offsets(len(secret.Value)) {
			in := straddle.Input(redact.Window-k, secret.Value)
			for _, line := range []string{"ERROR " + in, `level=error msg=m pad="` + in + `"`} {
				groups := aggregate(t, source{"-", line}).Groups
				if len(groups) != 1 {
					t.Fatalf("%s: got %d groups for %.60q", secret.Name, len(groups), line)
				}
				got := groups[0]
				if straddle.Leaks(got.Sample, secret.Value, 5) || straddle.Leaks(got.Template, secret.Value, 5) {
					t.Fatalf("%s: secret starting %d bytes before the window end leaked: %q %q", secret.Name, k, got.Sample, got.Template)
				}
			}
		}
	}
}
