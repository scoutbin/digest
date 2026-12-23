package record_test

import (
	"strings"
	"testing"
)

func TestReaderBinary(t *testing.T) {
	testcases := []struct {
		name, input string
		want        bool
	}{
		{"gzip", "\x1f\x8b\x08rest", true},
		{"zip", "PK\x03\x04rest", true},
		{"zstd", "\x28\xb5\x2f\xfdrest", true},
		{"bzip2", "BZh91AY&SYrest", true},
		{"nul on a later line", "ERROR a\nERROR b\x00\n", true},
		{"nul after the line limit", "ERROR " + strings.Repeat("a", maxLine) + "\x00\n", true},
		{"utf-16", "\xff\xfeE\x00R\x00R\x00", true},
		{"empty", "", false},
		{"text", "ERROR a\n", false},
		{"invalid utf-8", "ERROR \xff\xfe\n", false},
		{"signature on a later line", "ERROR a\n\x1f\x8b\n", false},
		{"text that starts like a zip", "PK violation\n", false},
		{"text that starts like bzip2", "BZh9 failed\n", false},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			if _, stats := readAll(t, tc.input); stats.Binary != tc.want {
				t.Errorf("binary = %v, want %v", stats.Binary, tc.want)
			}
		})
	}
}
