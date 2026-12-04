package record_test

import (
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"unicode/utf8"

	"github.com/scoutbin/digest/internal/record"
)

const maxLine = 1 << 20

func TestReader(t *testing.T) {
	type rec struct {
		line    int
		message string
	}
	testcases := []struct {
		name  string
		input string
		want  []rec
		stats record.Stats
	}{
		{
			name:  "continuations attach to the previous record",
			input: "2026-03-01T12:00:00Z ERROR boom\n  at a.go:1\n\tat b.go:2\n2026-03-01T12:00:01Z INFO ok\n",
			want:  []rec{{1, "boom"}, {4, "ok"}},
			stats: record.Stats{Lines: 4, Continuations: 2},
		},
		{
			name:  "continuation after a json record",
			input: "{\"level\":\"error\",\"msg\":\"boom\"}\n  at a.go:1\n",
			want:  []rec{{1, "boom"}},
			stats: record.Stats{Lines: 2, Continuations: 1},
		},
		{
			name:  "blank lines are skipped, count as lines and do not break continuation",
			input: "ERROR a\n\n   \n  trace\nERROR b\n",
			want:  []rec{{1, "a"}, {5, "b"}},
			stats: record.Stats{Lines: 5, Continuations: 1},
		},
		{
			name:  "indented first line is a record",
			input: "  orphan\n  tail\nERROR b\n",
			want:  []rec{{1, "orphan"}, {3, "b"}},
			stats: record.Stats{Lines: 3, Continuations: 1},
		},
		{
			name:  "crlf matches lf",
			input: "ERROR a\r\n  trace\r\nERROR b\r\n",
			want:  []rec{{1, "a"}, {3, "b"}},
			stats: record.Stats{Lines: 3, Continuations: 1},
		},
		{
			name:  "a carriage return before a crlf ends a line of its own",
			input: "ERROR a\r\r\nERROR b\n",
			want:  []rec{{1, "a"}, {3, "b"}},
			stats: record.Stats{Lines: 3},
		},
		{
			name:  "lone carriage returns end lines",
			input: "ERROR a\rERROR b\r  trace\rERROR c\r",
			want:  []rec{{1, "a"}, {2, "b"}, {4, "c"}},
			stats: record.Stats{Lines: 4, Continuations: 1},
		},
		{
			name:  "crlf split across the read buffer is one terminator",
			input: "ERROR " + strings.Repeat("a", 64<<10-6-1) + "\r\nERROR b\n",
			want:  []rec{{1, strings.Repeat("a", 64<<10-6-1)}, {2, "b"}},
			stats: record.Stats{Lines: 2},
		},
		{
			name:  "carriage return line over the limit is cut",
			input: "ERROR " + strings.Repeat("a", 2*maxLine) + "\rERROR b\r",
			want:  []rec{{1, strings.Repeat("a", maxLine-6)}, {2, "b"}},
			stats: record.Stats{Lines: 2, Truncated: 1},
		},
		{
			name:  "last line without newline",
			input: "ERROR a\nERROR b",
			want:  []rec{{1, "a"}, {2, "b"}},
			stats: record.Stats{Lines: 2},
		},
		{
			name:  "bom is removed from the first line only",
			input: "\xEF\xBB\xBFERROR a\n\xEF\xBB\xBFERROR b\n",
			want:  []rec{{1, "a"}, {2, "\xEF\xBB\xBFERROR b"}},
			stats: record.Stats{Lines: 2},
		},
		{
			name:  "invalid utf-8 run is replaced by one replacement character",
			input: "ERROR bad\xff\xfebyte\n",
			want:  []rec{{1, "bad\xEF\xBF\xBDbyte"}},
			stats: record.Stats{Lines: 1},
		},
		{
			name:  "line of exactly the limit is kept",
			input: "ERROR " + strings.Repeat("a", maxLine-6) + "\r\nERROR b\n",
			want:  []rec{{1, strings.Repeat("a", maxLine-6)}, {2, "b"}},
			stats: record.Stats{Lines: 2},
		},
		{
			name:  "line over the limit is cut",
			input: "ERROR " + strings.Repeat("a", maxLine-5) + "\nERROR b\n",
			want:  []rec{{1, strings.Repeat("a", maxLine-6)}, {2, "b"}},
			stats: record.Stats{Lines: 2, Truncated: 1},
		},
		{
			name:  "line of two limits is cut and the next line is read",
			input: "ERROR " + strings.Repeat("a", 2*maxLine) + "\r\nERROR b",
			want:  []rec{{1, strings.Repeat("a", maxLine-6)}, {2, "b"}},
			stats: record.Stats{Lines: 2, Truncated: 1},
		},
		{
			name:  "empty input",
			input: "",
			stats: record.Stats{},
		},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			r := record.NewReader(strings.NewReader(tc.input))
			var got []rec
			for {
				rc, err := r.Next()
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
				got = append(got, rec{rc.Line, rc.Message})
			}
			if len(got) != len(tc.want) {
				t.Fatalf("got %d records, want %d", len(got), len(tc.want))
			}
			for i := range tc.want {
				if got[i] != tc.want[i] {
					t.Errorf("record %d = {%d %.40q (len %d)}, want {%d %.40q (len %d)}",
						i, got[i].line, got[i].message, len(got[i].message), tc.want[i].line, tc.want[i].message, len(tc.want[i].message))
				}
			}
			if r.Stats() != tc.stats {
				t.Errorf("stats = %+v, want %+v", r.Stats(), tc.stats)
			}
		})
	}
}

func TestReaderCategoryLine(t *testing.T) {
	type rec struct {
		line    int
		level   record.Level
		message string
		timed   bool
	}
	const stamp = "2026-03-01T12:00:00Z "
	levels := []struct {
		name  string
		level record.Level
	}{
		{"crit", record.LevelFatal}, {"fail", record.LevelError}, {"warn", record.LevelWarn},
		{"info", record.LevelInfo}, {"dbug", record.LevelDebug}, {"trce", record.LevelTrace},
	}
	testcases := []struct {
		name  string
		input string
		want  []rec
		stats record.Stats
	}{
		{
			name:  "message is trimmed and still counts as a continuation",
			input: "info: Cat[0]\n\t  hello world  \t\n",
			want:  []rec{{1, record.LevelInfo, "Cat[0] hello world", false}},
			stats: record.Stats{Lines: 2, Continuations: 1},
		},
		{
			name:  "later continuations add nothing",
			input: "fail: Cat[7]\n      first\n      second\n   third\nwarn: Next[1]\n      other\n",
			want:  []rec{{1, record.LevelError, "Cat[7] first", false}, {5, record.LevelWarn, "Next[1] other", false}},
			stats: record.Stats{Lines: 6, Continuations: 4},
		},
		{
			name:  "blank lines before the continuation are skipped",
			input: "info: Cat[1]\n\n  hello\n",
			want:  []rec{{1, record.LevelInfo, "Cat[1] hello", false}},
			stats: record.Stats{Lines: 3, Continuations: 1},
		},
		{
			name:  "category line with a message is unchanged",
			input: "info: Cat[1] inline\n  more\n",
			want:  []rec{{1, record.LevelInfo, "Cat[1] inline", false}},
			stats: record.Stats{Lines: 2, Continuations: 1},
		},
		{
			name:  "category line before a record has no continuation",
			input: "info: Cat[1]\nwarn: Next[2] x\n",
			want:  []rec{{1, record.LevelInfo, "Cat[1]", false}, {2, record.LevelWarn, "Next[2] x", false}},
			stats: record.Stats{Lines: 2},
		},
		{
			name:  "category line at the end of the input",
			input: "info: Cat[1]",
			want:  []rec{{1, record.LevelInfo, "Cat[1]", false}},
			stats: record.Stats{Lines: 1},
		},
		{
			name:  "header without a category",
			input: "info: Cat\n  hello\n",
			want:  []rec{{1, record.LevelInfo, "Cat", false}},
			stats: record.Stats{Lines: 2, Continuations: 1},
		},
		{
			name:  "category with a non-numeric event id",
			input: "info: Cat[x]\n  hello\n",
			want:  []rec{{1, record.LevelInfo, "Cat[x]", false}},
			stats: record.Stats{Lines: 2, Continuations: 1},
		},
		{
			name:  "category without a level",
			input: "Cat[1]\n  hello\n",
			want:  []rec{{1, record.LevelNone, "Cat[1]", false}},
			stats: record.Stats{Lines: 2, Continuations: 1},
		},
		{
			name:  "json record is not a category line",
			input: "{\"level\":\"info\",\"msg\":\"Cat[1]\"}\n  hello\n",
			want:  []rec{{1, record.LevelInfo, "Cat[1]", false}},
			stats: record.Stats{Lines: 2, Continuations: 1},
		},
		{
			name:  "exception line as the first continuation completes nothing",
			input: "fail: Cat[0]\nSystem.InvalidOperationException: declined\n   at Shop.Charge()\n",
			want:  []rec{{1, record.LevelError, "Cat[0]", false}},
			stats: record.Stats{Lines: 3, Continuations: 2},
		},
	}
	for _, l := range levels {
		for _, lead := range []string{"", stamp} {
			name := l.name + " unstamped"
			if lead != "" {
				name = l.name + " stamped"
			}
			testcases = append(testcases, struct {
				name  string
				input string
				want  []rec
				stats record.Stats
			}{
				name:  name,
				input: lead + l.name + ": Microsoft.Hosting.Lifetime[14]\n      Now listening on: http://[::]:8080\n",
				want:  []rec{{1, l.level, "Microsoft.Hosting.Lifetime[14] Now listening on: http://[::]:8080", lead != ""}},
				stats: record.Stats{Lines: 2, Continuations: 1},
			})
		}
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			r := record.NewReader(strings.NewReader(tc.input))
			var got []rec
			for {
				rc, err := r.Next()
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
				got = append(got, rec{rc.Line, rc.Level, rc.Message, !rc.Time.IsZero()})
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("records = %+v, want %+v", got, tc.want)
			}
			if r.Stats() != tc.stats {
				t.Errorf("stats = %+v, want %+v", r.Stats(), tc.stats)
			}
		})
	}
}

func TestReaderCategoryLineMatchesSingleLine(t *testing.T) {
	read := func(input string) record.Record {
		rc, err := record.NewReader(strings.NewReader(input)).Next()
		if err != nil {
			t.Fatal(err)
		}
		rc.Line = 0
		return rc
	}
	two := read("2026-03-01T12:00:00Z fail: Cat[3]\n   boom\n")
	one := read("2026-03-01T12:00:00Z fail: Cat[3] boom\n")
	if two.Level != one.Level || !two.Time.Equal(one.Time) || two.Message != one.Message {
		t.Errorf("two-line record = %+v, single-line record = %+v", two, one)
	}
}

func readAll(t *testing.T, input string) ([]record.Record, record.Stats) {
	t.Helper()
	return readFrom(t, strings.NewReader(input))
}

func readFrom(t *testing.T, src io.Reader) ([]record.Record, record.Stats) {
	t.Helper()
	r := record.NewReader(src)
	var recs []record.Record
	for {
		rc, err := r.Next()
		if err == io.EOF {
			return recs, r.Stats()
		}
		if err != nil {
			t.Fatal(err)
		}
		recs = append(recs, rc)
	}
}

func TestReaderExceptionLine(t *testing.T) {
	type context struct{ name, input string }
	var (
		nothing   = context{"nothing", ""}
		rec       = context{"a record", "2026-03-01T12:00:00Z ERROR charge failed\n"}
		traceback = context{"a traceback header and its indented frames", rec.input +
			"Traceback (most recent call last):\n  File \"/app/shop/orders.py\", line 12, in charge\n    int(amount)\n"}
		tracebackFirst = context{"a traceback header with no record before it", "Traceback (most recent call last):\n  File \"x.py\", line 1\n\n"}
		pythonError    = context{"a traceback and its exception line", traceback.input + "ValueError: x\n"}
		crash          = context{"a Node.js crash header", rec.input + "/app/src/server.js:42\n"}
		crashSource    = context{"a Node.js crash header and its source line", crash.input + "throw new Error('boom');\n"}
		crashBlank     = context{"a Node.js crash header and a blank line", crash.input + "\n"}
		crashSourceGap = context{"a Node.js crash header, its source line and a blank line", crashSource.input + "\n"}
	)
	testcases := []struct {
		after     context
		line      string
		exception bool
	}{
		{rec, "Traceback (most recent call last):", true},
		{traceback, "ValueError: invalid literal for int() with base 10: 'x'", true},
		{traceback, "KeyboardInterrupt", true},
		{traceback, "Warning: deprecated call", false},
		{traceback, "2026-03-01 12:00:00,123 - shop.orders - INFO - retry", false},
		{rec, "ValueError: invalid literal for int() with base 10: 'x'", false},
		{rec, "During handling of the above exception, another exception occurred:", true},
		{rec, "The above exception was the direct cause of the following exception:", true},
		{rec, "java.net.SocketTimeoutException: Read timed out", true},
		{rec, "java.lang.NullPointerException", true},
		{rec, "com.example.shop.Outer$PaymentDeclinedException: declined", true},
		{rec, "System.InvalidOperationException: Order 42 failed", true},
		{rec, "Caused by: java.net.SocketTimeoutException: Read timed out", true},
		{rec, "Caused by: flaky network", false},
		{rec, "c.e.s.ShopApplication: started", false},
		{rec, "java.lang.ErrorHandler: started", false},
		{rec, "/app/src/server.js:42", true},
		{crash, "throw new Error('boom');", true},
		{crashSource, "^", true},
		{rec, "/app/src/server.js:42 listening", false},
		{rec, "Error: boom", true},
		{rec, "TypeError: x is not a function", true},
		{rec, "ValueError: x", false},
		{rec, "TypeError", false},
		{rec, "Errors: x", false},
		{rec, "Caused by: IOException: x", true},
		{rec, "Caused by: IOException", true},
		{rec, "Caused by: timeout: x", false},
		{rec, "Caused by: timeout", false},
		{rec, "}", true},
		{rec, "]", true},
		{rec, "},", true},
		{rec, "],", true},
		{rec, "} ", true},
		{rec, "} else {", false},
		{rec, "{", false},
		{rec, "}}", false},
		{rec, "]x", false},
		{nothing, "}", false},
		{rec, "Node.js v22.12.0", true},
		{rec, "Node.js v22 is out", false},
		{nothing, "Traceback (most recent call last):", false},
		{tracebackFirst, "ValueError: x", true},
		{pythonError, "KeyboardInterrupt", false},
		{traceback, "fail: x", false},
		{traceback, "KeyboardInterrupt ", true},
		{rec, "Node.js v.", false},
		{crash, "ERROR boom", true},
		{crashBlank, "ERROR boom", false},
		{crashSourceGap, "^", false},
		{rec, "^", false},
		{rec, "java.lang.2Error: x", false},
		{rec, "java.lang.Error:x", false},
	}
	for _, tc := range testcases {
		t.Run(tc.after.name+" then "+tc.line, func(t *testing.T) {
			before, beforeStats := readAll(t, tc.after.input)
			got, stats := readAll(t, tc.after.input+tc.line+"\n")
			wantRecords, wantContinuations := len(before)+1, beforeStats.Continuations
			if tc.exception {
				wantRecords, wantContinuations = len(before), beforeStats.Continuations+1
			}
			if len(got) != wantRecords || stats.Continuations != wantContinuations {
				t.Errorf("got %d records and %d continuations, want %d and %d",
					len(got), stats.Continuations, wantRecords, wantContinuations)
			}
		})
	}
}

func TestReaderExceptionReport(t *testing.T) {
	type rec struct {
		line    int
		level   record.Level
		message string
	}
	testcases := []struct {
		name  string
		input string
		want  []rec
		stats record.Stats
	}{
		{
			name: "python chained traceback",
			input: "2026-03-01 12:00:00,123 - shop.orders - ERROR - charge failed\n" +
				"Traceback (most recent call last):\n" +
				"  File \"/app/shop/orders.py\", line 12, in charge\n" +
				"    int(amount)\n" +
				"    ~~~^^^^^^^^\n" +
				"ValueError: x\n" +
				"\n" +
				"During handling of the above exception, another exception occurred:\n" +
				"\n" +
				"Traceback (most recent call last):\n" +
				"  File \"/app/shop/orders.py\", line 14, in charge\n" +
				"    raise RuntimeError(\"y\")\n" +
				"RuntimeError: y\n" +
				"2026-03-01 12:00:01,000 - shop.orders - INFO - retry\n",
			want:  []rec{{1, record.LevelError, "charge failed"}, {14, record.LevelInfo, "retry"}},
			stats: record.Stats{Lines: 14, Continuations: 10},
		},
		{
			name: "spring boot exception with a cause",
			input: "2026-03-01 12:00:00.123 ERROR 4242 --- [nio-8080-exec-1] c.e.s.OrderController : Order 42 failed\n" +
				"\n" +
				"java.net.SocketTimeoutException: Read timed out\n" +
				"\tat java.base/sun.nio.ch.NioSocketImpl.timedRead(NioSocketImpl.java:278)\n" +
				"Caused by: java.io.IOException: reset\n" +
				"\tat java.base/sun.nio.ch.NioSocketImpl.read(NioSocketImpl.java:300)\n" +
				"\t... 52 common frames omitted\n",
			want:  []rec{{1, record.LevelError, "Order 42 failed"}},
			stats: record.Stats{Lines: 7, Continuations: 5},
		},
		{
			name: "node.js uncaught exception",
			input: "{\"level\":30,\"time\":1772366400123,\"msg\":\"listening\"}\n" +
				"/app/src/server.js:42\n" +
				"    throw new Error('boom');\n" +
				"    ^\n" +
				"\n" +
				"Error: boom\n" +
				"    at Server.<anonymous> (/app/src/server.js:42:11)\n" +
				"\n" +
				"Node.js v22.12.0\n",
			want:  []rec{{1, record.LevelInfo, "listening"}, {6, record.LevelFatal, "boom"}},
			stats: record.Stats{Lines: 9, Continuations: 5},
		},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			recs, stats := readAll(t, tc.input)
			got := make([]rec, len(recs))
			for i, rc := range recs {
				got[i] = rec{rc.Line, rc.Level, rc.Message}
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("records = %+v, want %+v", got, tc.want)
			}
			if stats != tc.stats {
				t.Errorf("stats = %+v, want %+v", stats, tc.stats)
			}
		})
	}
}

func TestReaderMultiLineRecords(t *testing.T) {
	type rec struct {
		line    int
		level   record.Level
		message string
		timed   bool
	}
	const (
		julHeader = "Mar 01, 2026 12:00:00 PM orders.Story pay\n"
		panicHead = "2026/11/27 07:40:47 INFO shutting down\npanic: runtime error: invalid memory address\n"
		goDump    = "[signal SIGSEGV: segmentation violation code=0x1 addr=0x8 pc=0x2c7590]\n\ngoroutine 1 [running]:\n" +
			"main.(*metrics).flush(...)\n\tgithub.com/acme/story.go:28\nmain.run({0x6a6798, 0xd78a13a03b0}, 0x0)\n" +
			"\tgithub.com/acme/story.go:66 +0x5e0\nmain.main()\n\tgithub.com/acme/main.go:44 +0x238\n"
		crashBlock = "/app/src/server.js:42\n    throw new Error('boom');\n    ^\n\n"
	)
	testcases := []struct {
		name  string
		input string
		want  []rec
		stats record.Stats
	}{
		{
			name:  "jul stamp line and level line are one record",
			input: julHeader + "INFO: starting\n" + julHeader + "SEVERE: boom\n\tat a.b(C.java:1)\n",
			want:  []rec{{1, record.LevelInfo, "starting", true}, {3, record.LevelError, "boom", true}},
			stats: record.Stats{Lines: 5, Continuations: 3},
		},
		{
			name:  "jul level names",
			input: julHeader + "FINE: a\n" + julHeader + "WARNING: b\n" + julHeader + "CONFIG: c\n",
			want: []rec{
				{1, record.LevelDebug, "a", true}, {3, record.LevelWarn, "b", true}, {5, record.LevelInfo, "c", true},
			},
			stats: record.Stats{Lines: 6, Continuations: 3},
		},
		{
			name:  "jul stamp line with a logger name only",
			input: "Mar 1, 2026 1:00:00 AM orders.Story\nINFO: hi\n",
			want:  []rec{{1, record.LevelInfo, "hi", true}},
			stats: record.Stats{Lines: 2, Continuations: 1},
		},
		{
			name:  "jul stamp line without a level line",
			input: julHeader + "hello\n",
			want:  []rec{{1, record.LevelNone, "orders.Story pay", true}, {2, record.LevelNone, "hello", false}},
			stats: record.Stats{Lines: 2},
		},
		{
			name:  "jul level line completes only the line right after the stamp",
			input: julHeader + "java.lang.IllegalStateException: x\nINFO: y\n",
			want:  []rec{{1, record.LevelNone, "orders.Story pay", true}, {3, record.LevelInfo, "y", false}},
			stats: record.Stats{Lines: 3, Continuations: 1},
		},
		{
			name:  "jul level line after a completed pair is a record",
			input: julHeader + "INFO: a\nINFO: b\n",
			want:  []rec{{1, record.LevelInfo, "a", true}, {3, record.LevelInfo, "b", false}},
			stats: record.Stats{Lines: 3, Continuations: 1},
		},
		{
			name:  "level line without a stamp line",
			input: "INFO: a\nWARNING: b\n",
			want:  []rec{{1, record.LevelInfo, "a", false}, {2, record.LevelWarn, "b", false}},
			stats: record.Stats{Lines: 2},
		},
		{
			name:  "jul stamp line with a longer message is not a header",
			input: "Mar 01, 2026 12:00:00 PM a b c\nINFO: x\n",
			want:  []rec{{1, record.LevelNone, "a b c", true}, {2, record.LevelInfo, "x", false}},
			stats: record.Stats{Lines: 2},
		},
		{
			name:  "iso stamp line is not a jul header",
			input: "2026-03-01T12:00:00Z hello\nINFO: x\n",
			want:  []rec{{1, record.LevelNone, "hello", true}, {2, record.LevelInfo, "x", false}},
			stats: record.Stats{Lines: 2},
		},
		{
			name:  "jul header with a mixed case level name",
			input: julHeader + "Info: x\n",
			want:  []rec{{1, record.LevelNone, "orders.Story pay", true}, {2, record.LevelInfo, "x", false}},
			stats: record.Stats{Lines: 2},
		},
		{
			name: "uncaught python traceback is an error record completed by the exception line",
			input: "2026-03-01 12:00:00,123 - app - INFO - started\nTraceback (most recent call last):\n" +
				"  File \"x.py\", line 1, in <module>\nValueError: bad\n",
			want:  []rec{{1, record.LevelInfo, "started", true}, {2, record.LevelError, "ValueError: bad", false}},
			stats: record.Stats{Lines: 4, Continuations: 2},
		},
		{
			name: "uncaught chained traceback ends with the final exception line",
			input: "Traceback (most recent call last):\n  File \"x.py\", line 1\nOSError: a\n\n" +
				"The above exception was the direct cause of the following exception:\n\n" +
				"Traceback (most recent call last):\n  File \"x.py\", line 2\norders.PaymentError: b\nINFO next\n",
			want:  []rec{{1, record.LevelError, "orders.PaymentError: b", false}, {10, record.LevelInfo, "next", false}},
			stats: record.Stats{Lines: 10, Continuations: 6},
		},
		{
			name:  "uncaught traceback without an exception line keeps the header",
			input: "Traceback (most recent call last):\n  File \"x.py\", line 1\nINFO next\n",
			want:  []rec{{1, record.LevelError, "Traceback (most recent call last):", false}, {3, record.LevelInfo, "next", false}},
			stats: record.Stats{Lines: 3, Continuations: 1},
		},
		{
			name:  "traceback after a warning is its own record",
			input: "2026-03-01 12:00:00,123 - app - WARNING - slow\nTraceback (most recent call last):\nValueError: bad\n",
			want:  []rec{{1, record.LevelWarn, "slow", true}, {2, record.LevelError, "ValueError: bad", false}},
			stats: record.Stats{Lines: 3, Continuations: 1},
		},
		{
			name:  "traceback inside a logged error keeps the logged record",
			input: "2026-03-01 12:00:00,123 - app - ERROR - charge failed\nTraceback (most recent call last):\nValueError: bad\n",
			want:  []rec{{1, record.LevelError, "charge failed", true}},
			stats: record.Stats{Lines: 3, Continuations: 2},
		},
		{
			name:  "traceback inside a fatal record keeps the record",
			input: "2026-03-01 12:00:00,123 - app - CRITICAL - dead\nTraceback (most recent call last):\nValueError: bad\n",
			want:  []rec{{1, record.LevelFatal, "dead", true}},
			stats: record.Stats{Lines: 3, Continuations: 2},
		},
		{
			name:  "javascript error line after an error record joins it",
			input: "2026-03-01T12:00:00Z ERROR charge failed\nTypeError: x is not a function\n    at a (b.js:1:1)\n",
			want:  []rec{{1, record.LevelError, "charge failed", true}},
			stats: record.Stats{Lines: 3, Continuations: 2},
		},
		{
			name:  "standalone javascript error line is an error record",
			input: "2026-03-01T12:00:00Z INFO ok\nTypeError: x is not a function\n    at a (b.js:1:1)\nError: boom\n",
			want:  []rec{{1, record.LevelInfo, "ok", true}, {2, record.LevelError, "TypeError: x is not a function", false}},
			stats: record.Stats{Lines: 4, Continuations: 2},
		},
		{
			name:  "javascript error line as the first line",
			input: "Error: boom\n",
			want:  []rec{{1, record.LevelError, "boom", false}},
			stats: record.Stats{Lines: 1},
		},
		{
			name:  "error names that are not javascript built-ins stay records",
			input: "INFO ok\nValueError: x\nTypeError\nTypeError:x\n",
			want: []rec{
				{1, record.LevelInfo, "ok", false}, {2, record.LevelNone, "ValueError: x", false},
				{3, record.LevelNone, "TypeError", false}, {4, record.LevelNone, "TypeError:x", false},
			},
			stats: record.Stats{Lines: 4},
		},
		{
			name:  "error line after a node.js crash header is fatal",
			input: "INFO ok\n" + crashBlock + "TypeError: Cannot read properties of undefined\n    at route (a.js:1:1)\n\nNode.js v22.12.0\n",
			want:  []rec{{1, record.LevelInfo, "ok", false}, {6, record.LevelFatal, "TypeError: Cannot read properties of undefined", false}},
			stats: record.Stats{Lines: 9, Continuations: 5},
		},
		{
			name:  "error line after a node.js crash header follows an error record",
			input: "ERROR a\n" + crashBlock + "Error: boom\n",
			want:  []rec{{1, record.LevelError, "a", false}, {6, record.LevelFatal, "boom", false}},
			stats: record.Stats{Lines: 6, Continuations: 3},
		},
		{
			name:  "error line is fatal after a crash header without a caret line",
			input: "INFO ok\n/app/src/server.js:42\n    throw new Error('boom');\n\nError: boom\n",
			want:  []rec{{1, record.LevelInfo, "ok", false}, {5, record.LevelFatal, "boom", false}},
			stats: record.Stats{Lines: 5, Continuations: 2},
		},
		{
			name:  "other lines after a crash header are not fatal errors",
			input: "INFO ok\n" + crashBlock + "ValueError: x\nTypeError: y\n",
			want: []rec{
				{1, record.LevelInfo, "ok", false}, {6, record.LevelNone, "ValueError: x", false},
				{7, record.LevelError, "TypeError: y", false},
			},
			stats: record.Stats{Lines: 7, Continuations: 3},
		},
		{
			name:  "error line after a crash header and a log line is not fatal",
			input: "INFO ok\n" + crashBlock + "WARN a\n\nTypeError: y\n",
			want: []rec{
				{1, record.LevelInfo, "ok", false}, {6, record.LevelWarn, "a", false}, {8, record.LevelError, "TypeError: y", false},
			},
			stats: record.Stats{Lines: 8, Continuations: 3},
		},
		{
			name:  "thread exception in main is fatal and takes its frames",
			input: "INFO ok\nException in thread \"main\" java.lang.IllegalStateException: no\n\tat a.B.c(B.java:1)\nCaused by: IOException: x\n\tat d\n",
			want:  []rec{{1, record.LevelInfo, "ok", false}, {2, record.LevelFatal, "java.lang.IllegalStateException: no", false}},
			stats: record.Stats{Lines: 5, Continuations: 3},
		},
		{
			name:  "thread exception in another thread is an error",
			input: "ERROR a\nException in thread \"pool-1-thread-2\" java.lang.Error\n",
			want:  []rec{{1, record.LevelError, "a", false}, {2, record.LevelError, "java.lang.Error", false}},
			stats: record.Stats{Lines: 2},
		},
		{
			name:  "thread line without an exception is a record",
			input: "Exception in thread \"main\"\nException in thread main java.lang.Error: x\nException in thread \"main\" went wrong\n",
			want: []rec{
				{1, record.LevelNone, "Exception in thread \"main\"", false},
				{2, record.LevelNone, "Exception in thread main java.lang.Error: x", false},
				{3, record.LevelNone, "Exception in thread \"main\" went wrong", false},
			},
			stats: record.Stats{Lines: 3},
		},
		{
			name: "dotnet unhandled exception is fatal and takes its inner exception and frames",
			input: "info: Cat[1]\n      ok\nUnhandled exception. System.InvalidOperationException: bad\n" +
				" ---> System.Net.Sockets.SocketException (111): Connection refused\n   --- End of inner exception stack trace ---\n" +
				"   at Program.<Main>(String[] args)\n",
			want:  []rec{{1, record.LevelInfo, "Cat[1] ok", false}, {3, record.LevelFatal, "System.InvalidOperationException: bad", false}},
			stats: record.Stats{Lines: 6, Continuations: 4},
		},
		{
			name:  "unhandled exception text without an exception is a record",
			input: "Unhandled exception. disk full\nUnhandled exception: boom\n",
			want: []rec{
				{1, record.LevelNone, "Unhandled exception. disk full", false},
				{2, record.LevelNone, "Unhandled exception: boom", false},
			},
			stats: record.Stats{Lines: 2},
		},
		{
			name:  "closing brackets join the record before them",
			input: "INFO calling {\n  url: 'x',\n  more: [\n    1\n]\n},\n  ],\n}\nINFO next\n",
			want:  []rec{{1, record.LevelInfo, "calling {", false}, {9, record.LevelInfo, "next", false}},
			stats: record.Stats{Lines: 9, Continuations: 7},
		},
		{
			name:  "brackets that are not closing lines are records",
			input: "}\nINFO a\n} else {\n}}\n]x\n",
			want: []rec{
				{1, record.LevelNone, "}", false}, {2, record.LevelInfo, "a", false}, {3, record.LevelNone, "} else {", false},
				{4, record.LevelNone, "}}", false}, {5, record.LevelNone, "]x", false},
			},
			stats: record.Stats{Lines: 5},
		},
		{
			name:  "go panic is a fatal record with its goroutine dump",
			input: panicHead + goDump + "exit status 2\n2026/11/27 07:40:48 INFO restarted\n",
			want: []rec{
				{1, record.LevelInfo, "shutting down", true}, {2, record.LevelFatal, "runtime error: invalid memory address", false},
				{13, record.LevelInfo, "restarted", true},
			},
			stats: record.Stats{Lines: 13, Continuations: 9},
		},
		{
			name:  "go panic dump ends at a line that is not a dump line",
			input: panicHead + "goroutine 1 [running]:\nSomething happened (code 1)\nmain.main()\n",
			want: []rec{
				{1, record.LevelInfo, "shutting down", true}, {2, record.LevelFatal, "runtime error: invalid memory address", false},
				{4, record.LevelNone, "Something happened (code 1)", false}, {5, record.LevelNone, "main.main()", false},
			},
			stats: record.Stats{Lines: 5, Continuations: 1},
		},
		{
			name:  "go dump lines without a panic are records",
			input: "INFO ok\ngoroutine 1 [running]:\nmain.main()\nexit status 2\ncreated by main.main in goroutine 1\n",
			want: []rec{
				{1, record.LevelInfo, "ok", false}, {2, record.LevelNone, "goroutine 1 [running]:", false},
				{3, record.LevelNone, "main.main()", false}, {4, record.LevelNone, "exit status 2", false},
				{5, record.LevelNone, "created by main.main in goroutine 1", false},
			},
			stats: record.Stats{Lines: 5},
		},
		{
			name:  "go dump with another goroutine",
			input: "panic: boom\ngoroutine 6 [chan receive]:\nmain.worker()\n\tmain.go:9 +0x1\ncreated by main.main in goroutine 1\n\tmain.go:5 +0x2\n",
			want:  []rec{{1, record.LevelFatal, "boom", false}},
			stats: record.Stats{Lines: 6, Continuations: 5},
		},
	}
	for _, line := range []string{"goroutine x [running]:", "goroutine 1 [running]", "exit status two", "main.main(", "main.main", "main run()", "[signalled]"} {
		testcases = append(testcases, struct {
			name  string
			input string
			want  []rec
			stats record.Stats
		}{
			name:  "go panic then " + line,
			input: "panic: boom\n" + line + "\n",
			want:  []rec{{1, record.LevelFatal, "boom", false}, {2, record.LevelNone, line, false}},
			stats: record.Stats{Lines: 2},
		})
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			recs, stats := readAll(t, tc.input)
			got := make([]rec, len(recs))
			for i, rc := range recs {
				got[i] = rec{rc.Line, rc.Level, rc.Message, !rc.Time.IsZero()}
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("records = %+v, want %+v", got, tc.want)
			}
			if stats != tc.stats {
				t.Errorf("stats = %+v, want %+v", stats, tc.stats)
			}
		})
	}
}

func FuzzRead(f *testing.F) {
	seeds := []string{
		"2026-03-01 12:00:00,123 - shop.orders - ERROR - charge failed\nTraceback (most recent call last):\n  File \"/app/shop/orders.py\", line 12, in charge\n    int(amount)\nValueError: x\n\nDuring handling of the above exception, another exception occurred:\n\nTraceback (most recent call last):\n  File \"/app/shop/orders.py\", line 14, in charge\nRuntimeError: y\n2026-03-01 12:00:01,000 - shop.orders - INFO - retry\n",
		"2026-03-01 12:00:00.123 ERROR 4242 --- [nio-8080-exec-1] c.e.s.OrderController : Order 42 failed\n\njava.net.SocketTimeoutException: Read timed out\n\tat java.base/sun.nio.ch.NioSocketImpl.timedRead(NioSocketImpl.java:278)\nCaused by: java.io.IOException: reset\n\t... 52 common frames omitted\n",
		"{\"level\":30,\"msg\":\"listening\"}\n/app/src/server.js:42\n    throw new Error('boom');\n    ^\n\nError: boom\n    at Server.<anonymous> (/app/src/server.js:42:11)\n\nNode.js v22.12.0\n",
		"info: Microsoft.Hosting.Lifetime[14]\n      Now listening on: http://[::]:8080\nfail: Cat[0]\nSystem.InvalidOperationException: declined\n",
		"{\"level\":\"error\",\"msg\":\"boom\"}\nlevel=warn msg=slow\n2026-03-01T12:00:00Z INFO ok\n  tail\nplain words\n",
		"Mar 01, 2026 12:00:00 PM orders.Story start\nINFO: starting\nException in thread \"main\" java.lang.IllegalStateException: no\n\tat a\nCaused by: IOException: x\n",
		"INFO ok\nTraceback (most recent call last):\n  File \"x.py\", line 1\nValueError: x\n",
		"INFO ok\npanic: boom\n[signal SIGSEGV]\n\ngoroutine 1 [running]:\nmain.main()\n\tmain.go:44 +0x238\nexit status 2\n",
		"INFO calling {\n  a: 1\n}\nUnhandled exception. System.InvalidOperationException: x\n ---> y\n",
		"ERROR a\r\n  trace\r\n\r\nERROR b\r\n",
		"ERROR a\nERROR b",
		"\xEF\xBB\xBFERROR bad\xff\xfebyte\n\xEF\xBB\xBF  \n",
	}
	for _, seed := range seeds {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, input string) {
		if len(input) > maxLine {
			t.Skip()
		}
		lines := physicalLines(input)
		recs, stats := readAll(t, input)
		assertRecords(t, lines, recs, stats)

		chunked, chunkedStats := readFrom(t, iotest.OneByteReader(strings.NewReader(input)))
		if !reflect.DeepEqual(recs, chunked) || stats != chunkedStats {
			t.Errorf("one-byte reads of %q differ: %d records and %+v, want %d and %+v",
				input, len(chunked), chunkedStats, len(recs), stats)
		}
		if !strings.Contains(input, "\r") {
			crlf, crlfStats := readAll(t, strings.ReplaceAll(input, "\n", "\r\n"))
			if !reflect.DeepEqual(recs, crlf) || stats != crlfStats {
				t.Errorf("crlf form of %q differs: %d records and %+v, want %d and %+v",
					input, len(crlf), crlfStats, len(recs), stats)
			}
		}
	})
}

// physicalLines splits input the way SPEC section 4 describes, without the
// Reader's line limit.
func physicalLines(input string) []string {
	lines := strings.Split(input, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	for i, line := range lines {
		line = strings.TrimSuffix(line, "\r")
		if i == 0 {
			line = strings.TrimPrefix(line, "\xEF\xBB\xBF")
		}
		lines[i] = strings.ToValidUTF8(line, string(utf8.RuneError))
	}
	return lines
}

// assertRecords checks that every non-blank line is a record or a
// continuation, and that each record is its line parsed on its own, apart from
// a level it gains from the lines it joins, and a message that a continuation
// or a later line completes.
func assertRecords(t *testing.T, lines []string, recs []record.Record, stats record.Stats) {
	t.Helper()
	blank := 0
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			blank++
		}
	}
	if stats.Lines != len(lines) || len(recs)+stats.Continuations+blank != len(lines) {
		t.Errorf("%d records, %d continuations and %d blank lines of %d lines, stats = %+v",
			len(recs), stats.Continuations, blank, len(lines), stats)
	}
	prev := 0
	for _, rc := range recs {
		if rc.Line <= prev || rc.Line > len(lines) {
			t.Fatalf("record line %d after line %d of %d", rc.Line, prev, len(lines))
		}
		prev = rc.Line
		line := lines[rc.Line-1]
		want := record.Parse(line)
		completed := want.Format == record.FormatText && want.Level != record.LevelNone &&
			strings.HasPrefix(rc.Message, want.Message+" ")
		if strings.TrimSpace(line) == "" || rc.Format != want.Format || !rc.Time.Equal(want.Time) ||
			rc.Level < want.Level || !slices.Equal(rc.Fields, want.Fields) ||
			rc.Message != want.Message && !completed && !isLineSuffix(lines, rc.Message) {
			t.Errorf("record on line %d = %+v, want %+v of %q", rc.Line, rc, want, line)
		}
		if rc.Format == record.FormatText && rc.Message != strings.TrimSpace(rc.Message) {
			t.Errorf("record on line %d has message %q with surrounding whitespace", rc.Line, rc.Message)
		}
	}
}

func isLineSuffix(lines []string, message string) bool {
	return slices.ContainsFunc(lines, func(line string) bool {
		return strings.HasSuffix(strings.TrimSpace(line), message)
	})
}

func TestReaderCutJSONLine(t *testing.T) {
	body := strings.Repeat("A", maxLine+100000)
	testcases := []struct {
		name      string
		line      string
		wantLevel record.Level
		wantMsg   string
	}{
		{
			name:      "level in the tail",
			line:      `{"msg":"upload failed","body":"` + body + `","level":"fatal"}`,
			wantLevel: record.LevelFatal,
			wantMsg:   "upload failed",
		},
		{
			name:      "level in the head",
			line:      `{"level":"error","msg":"x","body":"` + body + `"}`,
			wantLevel: record.LevelError,
			wantMsg:   "x",
		},
		{
			name:      "numeric level in the tail",
			line:      `{"body":"` + body + `","level" : 50}`,
			wantLevel: record.LevelError,
		},
		{
			name:      "nested log level in the tail",
			line:      `{"body":"` + body + `","log":{"level":"warn"}}`,
			wantLevel: record.LevelWarn,
		},
		{
			name:      "level key with an unknown value is skipped",
			line:      `{"level":"loud","body":"` + body + `","severity":"critical"}`,
			wantLevel: record.LevelFatal,
		},
		{
			name:      "level beyond the tail is not found",
			line:      `{"body":"` + body + `","level":"fatal","pad":"` + strings.Repeat("B", 1<<20) + `"}`,
			wantLevel: record.LevelNone,
		},
		{
			name:      "line that is not json keeps no level",
			line:      "plain " + body + ` "level":"fatal"`,
			wantLevel: record.LevelNone,
		},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			for _, eol := range []string{"\n", "\r"} {
				recs, stats := readAll(t, tc.line+eol+"ERROR next"+eol)
				if len(recs) != 2 || stats.Truncated != 1 || stats.Lines != 2 {
					t.Fatalf("records = %d, stats = %+v, want 2 records and one truncated line", len(recs), stats)
				}
				if recs[0].Level != tc.wantLevel {
					t.Errorf("level = %v, want %v", recs[0].Level, tc.wantLevel)
				}
				if tc.wantMsg != "" && recs[0].Message != tc.wantMsg {
					t.Errorf("message = %.40q, want %q", recs[0].Message, tc.wantMsg)
				}
				if recs[1].Line != 2 || recs[1].Level != record.LevelError {
					t.Errorf("next record = line %d level %v, want line 2 level error", recs[1].Line, recs[1].Level)
				}
			}
		})
	}
}
