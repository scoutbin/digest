package record_test

import (
	"reflect"
	"strings"
	"testing"
)

func TestReaderIgnoresColor(t *testing.T) {
	testcases := []struct{ name, colored, plain string }{
		{"level", "2026-01-05 10:00:00 \x1b[31mERROR\x1b[0m Connection refused", "2026-01-05 10:00:00 ERROR Connection refused"},
		{"whole line", "\x1b[1;31m2026-01-05 10:00:00 ERROR Connection refused\x1b[0m", "2026-01-05 10:00:00 ERROR Connection refused"},
		{"empty and 256-color parameters", "\x1b[38;5;196mERROR\x1b[m refused", "ERROR refused"},
		{"colon parameters and line erase", "\x1b[38:2::255:0:0mERROR\x1b[K refused", "ERROR refused"},
		{"continuation", "ERROR boom\n\x1b[2m  at a.go:1\x1b[0m\nERROR next", "ERROR boom\n  at a.go:1\nERROR next"},
		{"line with only color", "ERROR a\n\x1b[0m\nERROR b", "ERROR a\n\nERROR b"},
		{"json line", "\x1b[32m{\"level\":\"error\",\"msg\":\"boom\"}\x1b[0m", `{"level":"error","msg":"boom"}`},
		{"escaped in json values", `{"level":"\u001b[31merror\u001b[39m","msg":"\u001b[1mboom\u001b[0m","job":"\u001b[36ma\u001b[0m"}`, `{"level":"error","msg":"boom","job":"a"}`},
		{"escaped in a json log object", `{"log":{"level":"\u001b[31merror\u001b[39m"},"msg":"boom"}`, `{"log":{"level":"error"},"msg":"boom"}`},
		{"escaped in logfmt values", `level="\x1b[31merror\x1b[0m" msg=boom`, `level="error" msg=boom`},
		{"level after the line limit", "{\"body\":\"" + strings.Repeat("a", maxLine) + "\",\"level\":\x1b[31m\"error\"\x1b[0m}", `{"body":"` + strings.Repeat("a", maxLine) + `","level":"error"}`},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got, gotStats := readAll(t, tc.colored+"\n")
			want, wantStats := readAll(t, tc.plain+"\n")
			if !reflect.DeepEqual(got, want) || gotStats != wantStats {
				t.Errorf("colored = %.300v %+v, plain = %.300v %+v", got, gotStats, want, wantStats)
			}
		})
	}
}

func TestReaderKeepsOtherEscapes(t *testing.T) {
	testcases := []struct{ name, message string }{
		{"no bracket", "a \x1b b"},
		{"no final letter", "a \x1b[31"},
		{"other final byte", "a \x1b[31! b"},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			recs, _ := readAll(t, "ERROR "+tc.message+"\n")
			if len(recs) != 1 || recs[0].Message != tc.message {
				t.Errorf("records = %+v, want one with message %q", recs, tc.message)
			}
		})
	}
}
