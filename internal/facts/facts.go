// Package facts aggregates the records of every source into the digest facts.
package facts

import (
	"cmp"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/scoutbin/digest/internal/record"
	"github.com/scoutbin/digest/internal/redact"
	"github.com/scoutbin/digest/internal/template"
)

const (
	maxGroups    = 10000
	maxTextRunes = 200
	ellipsis     = "..."
)

// Levels counts records per level, indexed by record.Level.
type Levels [7]int

// Formats counts records per format, indexed by record.Format.
type Formats [3]int

// Location is a line of a source. Source indexes Facts.Sources, which is in
// argument order.
type Location struct{ Source, Line int }

type Input struct {
	Lines         int
	Records       int
	Continuations int
	Unrecognized  int
	Truncated     int
	Binary        bool // any source
	Formats       Formats
}

type Source struct {
	Path    string
	Lines   int
	Records int
	Levels  Levels
}

// Time covers the timed records. PerMinute is rounded to one decimal and is
// only meaningful when Span is non-zero.
type Time struct {
	Earliest  time.Time
	Latest    time.Time
	Span      time.Duration
	PerMinute float64
	Untimed   int
}

// Group is every warn, error or fatal record sharing a level and a template.
// Earliest and Latest are zero when the group has no timed records.
type Group struct {
	Level    record.Level
	Template string
	Count    int
	Sample   string
	First    Location
	Last     Location
	Earliest time.Time
	Latest   time.Time
}

// Facts is the aggregate of all sources. Sources lists every source, Time is
// nil when no record has a timestamp, and Groups is sorted by count descending,
// then first location. Elapsed is the wall time spent reading and parsing the
// sources.
type Facts struct {
	Input        Input
	Sources      []Source
	Levels       Levels
	Time         *Time
	Groups       []Group
	GroupsCapped bool
	Ungrouped    int
	Elapsed      time.Duration
}

type groupKey struct {
	level    record.Level
	template string
}

// Aggregator accumulates sources in argument order.
type Aggregator struct {
	input     Input
	sources   []Source
	levels    Levels
	timed     int
	earliest  time.Time
	latest    time.Time
	groups    map[groupKey]*Group
	capped    bool
	ungrouped int
}

func New() *Aggregator {
	return &Aggregator{groups: make(map[groupKey]*Group)}
}

// Read consumes one source to its end.
func (a *Aggregator) Read(path string, r io.Reader) error {
	rd := record.NewReader(r)
	src := Source{Path: path}
	index := len(a.sources)
	for {
		rec, err := rd.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		src.Records++
		src.Levels[rec.Level]++
		a.add(Location{index, rec.Line}, rec)
	}
	stats := rd.Stats()
	src.Lines = stats.Lines
	a.input.Lines += stats.Lines
	a.input.Continuations += stats.Continuations
	a.input.Truncated += stats.Truncated
	a.input.Binary = a.input.Binary || stats.Binary
	a.sources = append(a.sources, src)
	return nil
}

func (a *Aggregator) add(loc Location, rec record.Record) {
	a.input.Records++
	a.input.Formats[rec.Format]++
	a.levels[rec.Level]++
	if rec.Unrecognized() {
		a.input.Unrecognized++
	}
	if !rec.Time.IsZero() {
		a.timed++
		widen(&a.earliest, &a.latest, rec.Time)
	}
	if rec.Level >= record.LevelWarn {
		a.group(loc, rec)
	}
}

func (a *Aggregator) group(loc Location, rec record.Record) {
	key := groupKey{rec.Level, template.Build(rec.Message)}
	g, ok := a.groups[key]
	if !ok {
		if len(a.groups) == maxGroups {
			a.capped = true
			a.ungrouped++
			return
		}
		// The sample can be a substring of the line, which it must not pin.
		g = &Group{Level: rec.Level, Template: key.template, Sample: strings.Clone(sample(rec)), First: loc}
		a.groups[key] = g
	}
	g.Count++
	g.Last = loc
	if !rec.Time.IsZero() {
		widen(&g.Earliest, &g.Latest, rec.Time)
	}
}

func widen(earliest, latest *time.Time, t time.Time) {
	if earliest.IsZero() || t.Before(*earliest) {
		*earliest = t
	}
	if t.After(*latest) {
		*latest = t
	}
}

// Facts returns the aggregate of everything read so far.
func (a *Aggregator) Facts() Facts {
	f := Facts{
		Input:        a.input,
		Sources:      a.sources,
		Levels:       a.levels,
		GroupsCapped: a.capped,
		Ungrouped:    a.ungrouped,
		Groups:       make([]Group, 0, len(a.groups)),
	}
	for _, g := range a.groups {
		f.Groups = append(f.Groups, *g)
	}
	slices.SortFunc(f.Groups, func(x, y Group) int {
		return cmp.Or(
			cmp.Compare(y.Count, x.Count),
			cmp.Compare(x.First.Source, y.First.Source),
			cmp.Compare(x.First.Line, y.First.Line),
		)
	})
	if a.timed > 0 {
		span := a.latest.Sub(a.earliest)
		f.Time = &Time{
			Earliest:  a.earliest,
			Latest:    a.latest,
			Span:      span,
			PerMinute: perMinute(a.timed, span),
			Untimed:   a.input.Records - a.timed,
		}
	}
	return f
}

// perMinute is records per minute over span, computed in integers and rounded
// to one decimal, half away from zero.
func perMinute(records int, span time.Duration) float64 {
	ms := span.Milliseconds()
	if ms == 0 {
		return 0
	}
	tenths, rem := int64(records)*600000/ms, int64(records)*600000%ms
	if 2*rem >= ms {
		tenths++
	}
	return float64(tenths) / 10
}

// sample is the masked message followed by the masked fields other than the
// record's time, level and message keys, cut to maxTextRunes runes.
func sample(rec record.Record) string {
	var parts []string
	size := 0
	if msg := redact.Bound(rec.Message, redact.Text); msg != "" {
		parts = append(parts, msg)
		size = len(msg)
	}
	for _, f := range rec.Extra() {
		if size > maxTextRunes {
			break
		}
		part := quoteIfAmbiguous(redact.Bound(f.Key, redact.Text)) + "=" + fieldValue(f)
		parts = append(parts, part)
		size += len(part) + 1
	}
	return Cut(strings.Join(parts, " "))
}

func quoteIfAmbiguous(s string) string {
	if s == "" || strings.ContainsAny(s, " =\"") {
		return strconv.Quote(s)
	}
	return s
}

func fieldValue(f record.Field) string {
	switch f.Kind {
	case record.KindObject:
		return "{...}"
	case record.KindArray:
		return "[...]"
	case record.KindNull:
		return "null"
	}
	v := redact.Field(f.Key, f.Kind, f.Value)
	if f.Kind == record.KindString {
		return quoteIfAmbiguous(v)
	}
	return v
}

// Cut limits s to maxTextRunes runes, ending in an ellipsis when it is longer.
func Cut(s string) string { return CutTo(s, maxTextRunes) }

// CutTo limits s to n runes, ending in an ellipsis when it is longer. n must
// be longer than the ellipsis.
func CutTo(s string, n int) string {
	if len(s) <= n {
		return s
	}
	runes := 0
	end := 0
	for i := range s {
		if runes == n-len(ellipsis) {
			end = i
		}
		runes++
		if runes > n {
			return s[:end] + ellipsis
		}
	}
	return s
}
