package report_test

import (
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/scoutbin/digest/internal/facts"
	"github.com/scoutbin/digest/internal/record"
	"github.com/scoutbin/digest/internal/report"
)

// column is the width of the count column that precedes every group row.
const column = len("  1  ")

// room is what is left of an 80 column row after the count column.
const room = 80 - column

// groupRows renders a single untimed group and returns the lines of its
// template, without the count column.
func groupRows(t *testing.T, template string) []string {
	t.Helper()
	f := facts.Facts{
		Sources: []facts.Source{{Path: "a.log"}},
		Groups:  []facts.Group{{Level: record.LevelError, Template: template, Count: 1}},
	}
	f.Input.Records = 1
	f.Levels[record.LevelError] = 1
	var out strings.Builder
	if err := report.Human(&out, f, false); err != nil {
		t.Fatal(err)
	}
	var rows []string
	for _, row := range strings.Split(out.String(), "\n")[1:] {
		if strings.HasPrefix(row, strings.Repeat(" ", column)+"a.log:") {
			return rows
		}
		rows = append(rows, row[min(len(row), column):])
	}
	t.Fatalf("no location row in:\n%s", out.String())
	return nil
}

func TestWrap(t *testing.T) {
	token := func(c string, n int) string { return strings.Repeat(c, n) }
	testcases := []struct {
		name string
		text string
		want []string
	}{
		{"fits", "a b c", []string{"a b c"}},
		{"breaks on space", token("a", 40) + " " + token("b", 40), []string{token("a", 40), token("b", 40)}},
		{"exact width stays", token("a", 37) + " " + token("b", room-38), []string{token("a", 37) + " " + token("b", room-38)}},
		{"long token is not split", "ab " + token("c", 90) + " cd", []string{"ab", token("c", 90), "cd"}},
		{"counts runes not bytes", token("→", 37) + " " + token("→", 37), []string{token("→", 37) + " " + token("→", 37)}},
		{"empty", "", []string{""}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			if got := groupRows(t, tc.text); !slices.Equal(got, tc.want) {
				t.Errorf("rows for %q = %q, want %q", tc.text, got, tc.want)
			}
		})
	}
}

func TestSpan(t *testing.T) {
	testcases := []struct {
		d    time.Duration
		want string
	}{
		{0, "0s"},
		{874 * time.Millisecond, "0.874s"},
		{42 * time.Second, "42s"},
		{599874 * time.Millisecond, "9m 59s"},
		{2*time.Hour + 14*time.Minute + 9*time.Second, "2h 14m"},
		{2*time.Hour + 5*time.Second, "2h"},
		{3*24*time.Hour + 4*time.Hour + 5*time.Minute, "3d 4h"},
		{time.Minute, "1m"},
	}
	day := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	for _, tc := range testcases {
		f := facts.Facts{Time: &facts.Time{Earliest: day, Latest: day.Add(tc.d), Span: tc.d}}
		f.Input.Records = 1
		var out strings.Builder
		if err := report.Human(&out, f, false); err != nil {
			t.Fatal(err)
		}
		got := ""
		for _, row := range strings.Split(out.String(), "\n") {
			if detail, ok := strings.CutPrefix(strings.TrimSpace(row), "span "); ok {
				got, _, _ = strings.Cut(detail, ",")
			}
		}
		if got != tc.want {
			t.Errorf("span(%v) = %q, want %q", tc.d, got, tc.want)
		}
	}
}

func TestEscape(t *testing.T) {
	testcases := []struct{ in, want string }{
		{"plain → text", "plain → text"},
		{"a\x1b[31mred", `a\x1b[31mred`},
		{"a\tb\r\nc", `a\tb\r\nc`},
		{"c1\u009bx\x7f", `c1\x9bx\x7f`},
		{"a\u202eb", `a\u202eb`},
		{"a\u2066b", `a\u2066b`},
		{"a\u2028b", `a\u2028b`},
		{"café", "café"},
	}
	for _, tc := range testcases {
		if got := report.Escape(tc.in); got != tc.want {
			t.Errorf("Escape(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestCut(t *testing.T) {
	long := func(n int) string { return string(slices.Repeat([]rune("é"), n)) }
	testcases := []struct{ in, want string }{
		{long(200), long(200)},
		{long(201), long(197) + "..."},
	}
	for _, tc := range testcases {
		if got := groupRows(t, tc.in); !slices.Equal(got, []string{tc.want}) {
			t.Errorf("rows for %d runes = %d rows, first %d runes, want one row of %d runes",
				len([]rune(tc.in)), len(got), len([]rune(got[0])), len([]rune(tc.want)))
		}
	}
}

func TestHumanLayout(t *testing.T) {
	day := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	group := func(count int, template, sample string) facts.Group {
		return facts.Group{
			Level: record.LevelError, Template: template, Count: count, Sample: sample,
			First: facts.Location{Line: 3591}, Last: facts.Location{Line: 4402},
			Earliest: day, Latest: day.Add(time.Minute),
		}
	}
	input := func(paths []string, groups ...facts.Group) facts.Facts {
		f := facts.Facts{Groups: groups}
		for _, p := range paths {
			f.Sources = append(f.Sources, facts.Source{Path: p, Lines: 6012, Records: 6012})
		}
		for _, g := range groups {
			f.Input.Records += g.Count
			f.Levels[g.Level] += g.Count
		}
		f.Input.Lines = f.Input.Records
		return f
	}
	web := []string{"logs/web.log"}
	path30 := func(c string) string { return "logs/" + strings.Repeat(c, 17) + "/app.log" }

	var many []facts.Group
	for n := 14; n >= 1; n-- {
		many = append(many, group(n, "template <num>", "sample"))
	}

	words := strings.Repeat("connection reset by peer while reading <num> bytes ", 5)
	token := "https://example.com/" + strings.Repeat("a", 90)
	crossing := group(7, "crossing", "s")
	crossing.Last = facts.Location{Source: 1, Line: 88}
	days := group(5, "spans days", "s")
	days.Latest = day.Add(20 * time.Hour)
	single := group(3, "single instant", "s")
	single.Latest, single.Last = single.Earliest, single.First
	fullDays := input(web, days, single)
	fullDays.Time = &facts.Time{Earliest: day, Latest: day.Add(24 * time.Hour)}
	farGroup := group(1, "far away", "s")
	farGroup.Last = farGroup.First
	farPath := "logs/" + strings.Repeat("d", 100) + ".log"
	farAway := input([]string{farPath}, farGroup)
	twoSources := input([]string{path30("a"), path30("b")}, crossing)
	twoSources.Sources[1].Lines, twoSources.Sources[1].Records = 2380123, 2380123

	testcases := []struct {
		name string
		f    facts.Facts
		want []string
	}{
		{
			"more groups line sits at the content column", input(web, many...),
			[]string{
				"ERROR  105 records, 14 groups",
				"  14  template <num>",
				"      +4 more groups (10 records), see --json",
			},
		},
		{
			"template and sample wrap with a hanging indent", input(web, group(2, words, words+token)),
			[]string{
				"  2  connection reset by peer while reading <num> bytes connection reset by peer",
				"     while reading <num> bytes connection reset by peer while reading <num>",
				"     bytes connection reset by peer while reading <num>...",
				"     e.g. connection reset by peer while reading <num> bytes connection reset by",
				"          peer while reading <num> bytes connection reset by peer while reading",
				"          <num> bytes connection reset by peer while reading <num> bytes",
				"          connection reset by peer while reading <num> bytes",
				"          " + token,
			},
		},
		{
			"two sources with 30 rune paths", twoSources,
			[]string{
				"     12:00:00.000 → 12:01:00.000",
				"     logs/aaaaaaaaaaaaaaaaa/app.log:3591 → logs/bbbbbbbbbbbbbbbbb/app.log:88",
				"    lines  records  fatal  error  warn  info  debug  trace  none",
				"  logs/aaaaaaaaaaaaaaaaa/app.log",
				"     6012     6012      0      0     0     0      0      0     0",
				"  logs/bbbbbbbbbbbbbbbbb/app.log",
				"  2380123  2380123      0      0     0     0      0      0     0",
			},
		},
		{
			"over-long location gets its own row", farAway,
			[]string{
				"     12:00:00.000 → 12:01:00.000",
				"     " + farPath + ":3591",
			},
		},
		{
			"full timestamps move the location to its own row", fullDays,
			[]string{
				"     2026-03-01T12:00:00.000Z → 2026-03-02T08:00:00.000Z",
				"     logs/web.log:3591 → 4402",
				"     2026-03-01T12:00:00.000Z" + strings.Repeat(" ", 27) + "  logs/web.log:3591",
				"time:     2026-03-01T12:00:00.000Z → 2026-03-02T12:00:00.000Z",
			},
		},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			var out strings.Builder
			if err := report.Human(&out, tc.f, false); err != nil {
				t.Fatal(err)
			}
			rows := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
			for _, row := range rows {
				if strings.HasSuffix(row, " ") {
					t.Errorf("trailing space: %q", row)
				}
				if utf8.RuneCountInString(row) > 80 && len(strings.Fields(row)) != 1 {
					t.Errorf("row over 80 runes holds more than one token: %q", row)
				}
			}
			for _, want := range tc.want {
				if !slices.Contains(rows, want) {
					t.Errorf("missing row %q", want)
				}
			}
		})
	}
}

func TestReadTimeLine(t *testing.T) {
	testcases := []struct {
		name    string
		sources int
		elapsed time.Duration
		want    string
	}{
		{"one file", 1, 12 * time.Millisecond, "read and parsed 1 file in 12 ms"},
		{"two files", 2, 12 * time.Millisecond, "read and parsed 2 files in 12 ms"},
		{"whole milliseconds", 3, 1999 * time.Microsecond, "read and parsed 3 files in 1 ms"},
		{"under a millisecond", 1, 900 * time.Microsecond, "read and parsed 1 file in 0 ms"},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			f := facts.Facts{Sources: make([]facts.Source, tc.sources), Elapsed: tc.elapsed}
			f.Input.Records = 1
			f.Levels[record.LevelInfo] = 1
			var out strings.Builder
			if err := report.Human(&out, f, false); err != nil {
				t.Fatal(err)
			}
			rows := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
			if got := rows[len(rows)-1]; got != tc.want {
				t.Errorf("last row = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestNoRecordsOmitsReadTime(t *testing.T) {
	testcases := []struct {
		name  string
		lines int
		want  string
	}{
		{"no lines", 0, "no records (0 lines read)\n"},
		{"one line", 1, "no records (1 line read)\n"},
		{"several lines", 3, "no records (3 lines read)\n"},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			f := facts.Facts{Sources: []facts.Source{{Path: "a.log"}}, Elapsed: 12 * time.Millisecond}
			f.Input.Lines = tc.lines
			var out strings.Builder
			if err := report.Human(&out, f, false); err != nil {
				t.Fatal(err)
			}
			if out.String() != tc.want {
				t.Errorf("output = %q, want %q", out.String(), tc.want)
			}
		})
	}
}

func TestJSONIgnoresElapsed(t *testing.T) {
	render := func(elapsed time.Duration) string {
		f := facts.Facts{Sources: []facts.Source{{Path: "a.log"}}, Elapsed: elapsed}
		f.Input.Records = 1
		f.Levels[record.LevelInfo] = 1
		var out strings.Builder
		if err := report.JSON(&out, f); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	if fast, slow := render(time.Millisecond), render(time.Hour); fast != slow {
		t.Errorf("json depends on elapsed:\n%s\n%s", fast, slow)
	}
}
