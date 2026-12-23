package facts_test

import (
	"strings"
	"testing"

	"github.com/scoutbin/digest/internal/facts"
)

func TestBinaryCoversEverySource(t *testing.T) {
	const text, gzip = "ERROR a\n", "\x1f\x8b\x08rest"
	testcases := []struct {
		name    string
		sources []string
		want    bool
	}{
		{"text only", []string{text, text}, false},
		{"binary first", []string{gzip, text}, true},
		{"binary last", []string{text, gzip}, true},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			agg := facts.New()
			for _, s := range tc.sources {
				if err := agg.Read("app.log", strings.NewReader(s)); err != nil {
					t.Fatal(err)
				}
			}
			if got := agg.Facts().Input.Binary; got != tc.want {
				t.Errorf("binary = %v, want %v", got, tc.want)
			}
		})
	}
}
