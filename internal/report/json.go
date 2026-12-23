package report

import (
	"encoding/json"
	"io"
	"time"

	"github.com/scoutbin/digest/internal/facts"
	"github.com/scoutbin/digest/internal/record"
)

type jsonLevels struct {
	Fatal int `json:"fatal"`
	Error int `json:"error"`
	Warn  int `json:"warn"`
	Info  int `json:"info"`
	Debug int `json:"debug"`
	Trace int `json:"trace"`
	None  int `json:"none"`
}

type jsonFormats struct {
	JSON   int `json:"json"`
	Logfmt int `json:"logfmt"`
	Text   int `json:"text"`
}

type jsonInput struct {
	Lines         int         `json:"lines"`
	Records       int         `json:"records"`
	Continuations int         `json:"continuations"`
	Unrecognized  int         `json:"unrecognized"`
	Truncated     int         `json:"truncated"`
	Binary        bool        `json:"binary"`
	Formats       jsonFormats `json:"formats"`
}

type jsonSource struct {
	Path    string     `json:"path"`
	Lines   int        `json:"lines"`
	Records int        `json:"records"`
	Levels  jsonLevels `json:"levels"`
}

type jsonTime struct {
	Earliest    string   `json:"earliest"`
	Latest      string   `json:"latest"`
	SpanSeconds float64  `json:"span_seconds"`
	PerMinute   *float64 `json:"per_minute"`
	Untimed     int      `json:"untimed"`
}

type jsonLocation struct {
	Source string `json:"source"`
	Line   int    `json:"line"`
}

type jsonGroup struct {
	Level    string       `json:"level"`
	Template string       `json:"template"`
	Count    int          `json:"count"`
	Sample   string       `json:"sample"`
	First    jsonLocation `json:"first"`
	Last     jsonLocation `json:"last"`
	Earliest *string      `json:"earliest"`
	Latest   *string      `json:"latest"`
}

type document struct {
	Input        jsonInput    `json:"input"`
	Sources      []jsonSource `json:"sources"`
	Levels       jsonLevels   `json:"levels"`
	Time         *jsonTime    `json:"time"`
	Groups       []jsonGroup  `json:"groups"`
	GroupsCapped bool         `json:"groups_capped"`
	Ungrouped    int          `json:"ungrouped"`
}

// JSON writes f to w as one compact JSON document ending in a newline. Groups
// below min are left out, and the totals stay whole.
func JSON(w io.Writer, f facts.Facts, min record.Level) error {
	doc := document{
		Input: jsonInput{
			Lines:         f.Input.Lines,
			Records:       f.Input.Records,
			Continuations: f.Input.Continuations,
			Unrecognized:  f.Input.Unrecognized,
			Truncated:     f.Input.Truncated,
			Binary:        f.Input.Binary,
			Formats: jsonFormats{
				JSON:   f.Input.Formats[record.FormatJSON],
				Logfmt: f.Input.Formats[record.FormatLogfmt],
				Text:   f.Input.Formats[record.FormatText],
			},
		},
		Sources:      []jsonSource{},
		Levels:       levels(f.Levels),
		Time:         timeFacts(f.Time),
		Groups:       []jsonGroup{},
		GroupsCapped: f.GroupsCapped,
		Ungrouped:    f.Ungrouped,
	}
	if len(f.Sources) > 1 {
		for _, s := range f.Sources {
			doc.Sources = append(doc.Sources, jsonSource{Path: s.Path, Lines: s.Lines, Records: s.Records, Levels: levels(s.Levels)})
		}
	}
	for _, g := range f.Groups {
		if g.Level < min {
			continue
		}
		doc.Groups = append(doc.Groups, group(f.Sources, g))
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(doc)
}

func group(sources []facts.Source, g facts.Group) jsonGroup {
	return jsonGroup{
		Level:    g.Level.String(),
		Template: g.Template,
		Count:    g.Count,
		Sample:   g.Sample,
		First:    location(sources, g.First),
		Last:     location(sources, g.Last),
		Earliest: timestamp(g.Earliest),
		Latest:   timestamp(g.Latest),
	}
}

func location(sources []facts.Source, l facts.Location) jsonLocation {
	return jsonLocation{Source: sources[l.Source].Path, Line: l.Line}
}

func levels(l facts.Levels) jsonLevels {
	return jsonLevels{
		Fatal: l[record.LevelFatal], Error: l[record.LevelError], Warn: l[record.LevelWarn],
		Info: l[record.LevelInfo], Debug: l[record.LevelDebug], Trace: l[record.LevelTrace],
		None: l[record.LevelNone],
	}
}

func timeFacts(t *facts.Time) *jsonTime {
	if t == nil {
		return nil
	}
	out := &jsonTime{
		Earliest:    t.Earliest.UTC().Format(timeLayout),
		Latest:      t.Latest.UTC().Format(timeLayout),
		SpanSeconds: float64(t.Span.Milliseconds()) / 1000,
		Untimed:     t.Untimed,
	}
	if t.Span.Milliseconds() != 0 {
		out.PerMinute = &t.PerMinute
	}
	return out
}

func timestamp(t time.Time) *string {
	if t.IsZero() {
		return nil
	}
	s := t.UTC().Format(timeLayout)
	return &s
}
