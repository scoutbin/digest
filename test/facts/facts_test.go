package facts_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/scoutbin/digest/internal/facts"
	"github.com/scoutbin/digest/internal/record"
)

type source struct{ path, input string }

func aggregate(t testing.TB, sources ...source) facts.Facts {
	t.Helper()
	a := facts.New()
	for _, s := range sources {
		if err := a.Read(s.path, strings.NewReader(s.input)); err != nil {
			t.Fatal(err)
		}
	}
	return a.Facts()
}

func ts(s string) time.Time {
	v, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		panic(err)
	}
	return v
}

func TestAggregate(t *testing.T) {
	web := source{"a.log", strings.Join([]string{
		"2026-03-01T12:00:05.250Z ERROR upstream timeout after 5000ms",
		"2026-03-01T12:00:01Z WARN slow request",
		"2026-03-01T12:00:09.500Z ERROR upstream timeout after 40ms",
		"  at handler.go:12",
		"2026-03-01T12:00:02Z INFO ok",
	}, "\n")}
	worker := source{"b.log", strings.Join([]string{
		"2026-03-01T12:00:00Z ERROR upstream timeout after 7ms",
		`{"level":"warn","msg":"slow request"}`,
		"no level here",
	}, "\n")}

	testcases := []struct {
		name    string
		sources []source
		want    facts.Facts
	}{
		{
			name:    "groups, first and last location, and time across sources",
			sources: []source{web, worker},
			want: facts.Facts{
				Input: facts.Input{Lines: 8, Records: 7, Continuations: 1, Unrecognized: 1,
					Formats: facts.Formats{record.FormatText: 6, record.FormatJSON: 1}},
				Sources: []facts.Source{
					{Path: "a.log", Lines: 5, Records: 4, Levels: facts.Levels{record.LevelError: 2, record.LevelWarn: 1, record.LevelInfo: 1}},
					{Path: "b.log", Lines: 3, Records: 3, Levels: facts.Levels{record.LevelError: 1, record.LevelWarn: 1, record.LevelNone: 1}},
				},
				Levels: facts.Levels{record.LevelError: 3, record.LevelWarn: 2, record.LevelInfo: 1, record.LevelNone: 1},
				Time: &facts.Time{
					Earliest: ts("2026-03-01T12:00:00Z"), Latest: ts("2026-03-01T12:00:09.500Z"),
					Span: 9500 * time.Millisecond, PerMinute: 31.6, Untimed: 2,
				},
				Groups: []facts.Group{
					{
						Level: record.LevelError, Template: "upstream timeout after <num>", Count: 3,
						Sample: "upstream timeout after 5000ms",
						First:  facts.Location{Source: 0, Line: 1}, Last: facts.Location{Source: 1, Line: 1},
						Earliest: ts("2026-03-01T12:00:00Z"), Latest: ts("2026-03-01T12:00:09.500Z"),
					},
					{
						Level: record.LevelWarn, Template: "slow request", Count: 2,
						Sample: "slow request",
						First:  facts.Location{Source: 0, Line: 2}, Last: facts.Location{Source: 1, Line: 2},
						Earliest: ts("2026-03-01T12:00:01Z"), Latest: ts("2026-03-01T12:00:01Z"),
					},
				},
			},
		},
		{
			name:    "no timestamps leaves time absent",
			sources: []source{{"-", "ERROR boom\nERROR boom\n"}},
			want: facts.Facts{
				Input:   facts.Input{Lines: 2, Records: 2, Formats: facts.Formats{record.FormatText: 2}},
				Sources: []facts.Source{{Path: "-", Lines: 2, Records: 2, Levels: facts.Levels{record.LevelError: 2}}},
				Levels:  facts.Levels{record.LevelError: 2},
				Groups: []facts.Group{{
					Level: record.LevelError, Template: "boom", Count: 2, Sample: "boom",
					First: facts.Location{Line: 1}, Last: facts.Location{Line: 2},
				}},
			},
		},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := aggregate(t, tc.sources...)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got  %+v\nwant %+v", got, tc.want)
			}
		})
	}
}

func TestGroupOrder(t *testing.T) {
	testcases := []struct {
		name    string
		sources []source
		want    []string
	}{
		{
			name:    "count descending, then first location",
			sources: []source{{"a", "ERROR one\nERROR two\nERROR two\nWARN three\nERROR four\n"}},
			want:    []string{"two", "one", "three", "four"},
		},
		{
			name: "ties across sources follow argument order",
			sources: []source{
				{"a", "\n\n\nERROR late\n"},
				{"b", "ERROR early\n"},
			},
			want: []string{"late", "early"},
		},
		{
			name:    "same template at different levels is two groups",
			sources: []source{{"a", "WARN same\nERROR same\n"}},
			want:    []string{"same", "same"},
		},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			for _, g := range aggregate(t, tc.sources...).Groups {
				got = append(got, g.Template)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSourceOrderChangesOnlyLocations(t *testing.T) {
	a := source{"a", "2026-03-01T12:00:01Z ERROR boom 1\n2026-03-01T12:00:03Z WARN slow\n"}
	b := source{"b", "2026-03-01T12:00:02Z ERROR boom 2\n"}
	ab, ba := aggregate(t, a, b), aggregate(t, b, a)

	if ab.Input != ba.Input || ab.Levels != ba.Levels || !reflect.DeepEqual(ab.Time, ba.Time) {
		t.Errorf("totals differ: %+v %+v / %+v %+v", ab.Input, ab.Time, ba.Input, ba.Time)
	}
	if len(ab.Groups) != len(ba.Groups) {
		t.Fatalf("group counts differ: %d vs %d", len(ab.Groups), len(ba.Groups))
	}
	for i := range ab.Groups {
		x, y := ab.Groups[i], ba.Groups[i]
		if x.Level != y.Level || x.Template != y.Template || x.Count != y.Count || x.Earliest != y.Earliest || x.Latest != y.Latest {
			t.Errorf("group %d differs beyond locations: %+v vs %+v", i, x, y)
		}
	}
	if ab.Groups[0].Sample != "boom 1" || ba.Groups[0].Sample != "boom 2" {
		t.Errorf("sample is not the first record in input order: %q, %q", ab.Groups[0].Sample, ba.Groups[0].Sample)
	}
}

func TestPerMinute(t *testing.T) {
	testcases := []struct {
		name    string
		records int
		span    time.Duration
		want    float64
	}{
		{"rounds down", 6012, 599874 * time.Millisecond, 601.3},
		{"rounds up", 5, 9500 * time.Millisecond, 31.6},
		{"exact half rounds away from zero", 3, 20 * time.Minute, 0.2},
		{"exact half below one tenth", 2, 40 * time.Minute, 0.1},
		{"millisecond span", 2, time.Millisecond, 120000},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			var in strings.Builder
			base := ts("2026-03-01T12:00:00Z")
			for i := range tc.records {
				at := base
				if i == tc.records-1 {
					at = base.Add(tc.span)
				}
				fmt.Fprintf(&in, "%s INFO tick\n", at.Format("2006-01-02T15:04:05.000Z"))
			}
			got := aggregate(t, source{"-", in.String()}).Time
			if got.Span != tc.span || got.PerMinute != tc.want {
				t.Errorf("span %v rate %v, want span %v rate %v", got.Span, got.PerMinute, tc.span, tc.want)
			}
		})
	}

	t.Run("zero span", func(t *testing.T) {
		got := aggregate(t, source{"-", "2026-03-01T12:00:00Z INFO a\n2026-03-01T12:00:00Z INFO b\n"}).Time
		if got.Span != 0 || got.PerMinute != 0 {
			t.Errorf("got %+v", got)
		}
	})
}

func TestGroupCap(t *testing.T) {
	word := func(i int) string {
		b := []byte("aaaa")
		for j := 3; j >= 0; j-- {
			b[j] += byte(i % 26)
			i /= 26
		}
		return string(b)
	}
	testcases := []struct {
		name          string
		distinct      int
		wantGroups    int
		wantCapped    bool
		wantUngrouped int
	}{
		{"at the limit", 10000, 10000, false, 0},
		{"over the limit", 10003, 10000, true, 3},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			var in strings.Builder
			for i := range tc.distinct {
				fmt.Fprintf(&in, "ERROR w%s\n", word(i))
			}
			in.WriteString("ERROR waaaa\n")
			got := aggregate(t, source{"-", in.String()})
			if len(got.Groups) != tc.wantGroups || got.GroupsCapped != tc.wantCapped || got.Ungrouped != tc.wantUngrouped {
				t.Errorf("groups %d capped %v ungrouped %d", len(got.Groups), got.GroupsCapped, got.Ungrouped)
			}
			if got.Groups[0].Template != "waaaa" || got.Groups[0].Count != 2 {
				t.Errorf("existing group stopped counting: %+v", got.Groups[0])
			}
			if got.Levels[record.LevelError] != tc.distinct+1 {
				t.Errorf("level count %d, want %d", got.Levels[record.LevelError], tc.distinct+1)
			}
		})
	}
}

func TestSample(t *testing.T) {
	long := strings.Repeat("é", 300)
	testcases := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "text record is the message after timestamp and level",
			input: "2026-03-01T12:00:00Z ERROR db timeout",
			want:  "db timeout",
		},
		{
			name: "field values: quoting, empty, null, nested, masked",
			input: `{"time":"2026-03-01T12:00:00Z","level":"error","msg":"boom","a":"x y","b":"p=q","c":"say \"hi\"","d":"","e":null,` +
				`"f":{"k":1},"g":[1],"h":true,"i":3,"password":"hunter2"}`,
			want: `boom a="x y" b="p=q" c="say \"hi\"" d="" e=null f={...} g=[...] h=true i=3 password=<secret>`,
		},
		{
			name: "keys are masked and quoted when ambiguous, values stay decided by the original key",
			input: `{"level":"error","msg":"m","user@example.com":"x","tok=abcdefghijklmnopqrstuvwxyz0123":"y",` +
				`"a b":"1","":"2","say \"hi\"":"3","api_key":"k","request.id":"4"}`,
			want: `m ***@***.com=x "tok=<token>"=y "a b"=1 ""=2 "say \"hi\""=3 api_key=<secret> request.id=4`,
		},
		{
			name:  "message with whitespace after a credential separator",
			input: `{"level":"error","msg":"login password:\nhunter2 failed"}`,
			want:  "login password:\n<secret> failed",
		},
		{
			name:  "message with whitespace before a credential separator",
			input: `{"level":"error","msg":"login password\u202f: hunter2 failed"}`,
			want:  "login password\u202f: <secret> failed",
		},
		{
			name:  "value shape between non-breaking spaces",
			input: `{"level":"error","msg":"from\u00a010.0.4.17\u00a0failed"}`,
			want:  "from\u00a010.*.*.*\u00a0failed",
		},
		{
			name:  "logfmt omits time, level and message keys",
			input: `ts=2026-03-01T12:00:00Z level=error msg="disk full" path=/var`,
			want:  `disk full path=/var`,
		},
		{
			name:  "only the first present key of each list is omitted",
			input: `{"level":"error","msg":"boom","message":"other","ts":"2026-03-01T12:00:00Z","time":"2026-03-01T12:00:01Z"}`,
			want:  `boom message=other ts=2026-03-01T12:00:00Z`,
		},
		{
			name:  "no message starts with the fields",
			input: `{"level":"error","a":1}`,
			want:  `a=1`,
		},
		{
			name:  "cut at 197 runes plus marker",
			input: "ERROR " + long,
			want:  strings.Repeat("é", 197) + "...",
		},
		{
			name:  "exactly 200 runes is kept",
			input: "ERROR " + strings.Repeat("é", 200),
			want:  strings.Repeat("é", 200),
		},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := aggregate(t, source{"-", tc.input}).Groups[0].Sample
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
			if utf8.RuneCountInString(got) > 200 {
				t.Errorf("sample has %d runes", utf8.RuneCountInString(got))
			}
		})
	}
}

func BenchmarkRead(b *testing.B) {
	levels := []string{"info", "info", "info", "warn", "error"}
	testcases := []struct{ name, line string }{
		{"json", `{"time":"2026-03-01T12:00:00.123Z","level":%q,"msg":"upstream timeout after %dms","route":"/api/orders","client_ip":"10.0.4.17"}`},
		{"logfmt", `time=2026-03-01T12:00:00.123Z level=%s msg="upstream timeout after %dms" route=/api/orders client_ip=10.0.4.17`},
		{"text", `2026-03-01T12:00:00.123Z %s upstream timeout after %dms route=/api/orders client_ip=10.0.4.17`},
		{"text space-separated stamp", `2026-03-01 12:00:00,986 %s upstream timeout after %dms route=/api/orders client_ip=10.0.4.17`},
		{"text lenient header", `[12-3] 2026-03-01T12:00:00.123+00:00 %s - [Indexer] upstream timeout after %dms route=/api/orders client_ip=10.0.4.17`},
		{"json behind a timestamp prefix", `2026-03-01T12:00:00.123456789Z {"level":%q,"msg":"upstream timeout after %dms","route":"/api/orders","client_ip":"10.0.4.17"}`},
	}
	for _, tc := range testcases {
		var in strings.Builder
		for i := range 2000 {
			fmt.Fprintf(&in, tc.line+"\n", levels[i%len(levels)], i)
		}
		input := in.String()
		b.Run(tc.name, func(b *testing.B) {
			b.SetBytes(int64(len(input)))
			for range b.N {
				a := facts.New()
				if err := a.Read("-", strings.NewReader(input)); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
