package report

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/scoutbin/digest/internal/facts"
	"github.com/scoutbin/digest/internal/record"
)

const onelineTemplate = 60

// status is what the one-line output reports. Level is the highest problem
// level at or above the threshold, or LevelNone for ok. Groups counts the
// groups at or above the threshold, and Top is the most frequent group of
// Level, nil for ok.
type status struct {
	from   record.Level
	level  record.Level
	groups int
	top    *facts.Group
}

func newStatus(f facts.Facts, min record.Level) status {
	s := status{from: max(min, record.LevelWarn)}
	for l := record.LevelFatal; l >= s.from; l-- {
		if f.Levels[l] > 0 {
			s.level = l
			break
		}
	}
	for i, g := range f.Groups {
		if g.Level < s.from {
			continue
		}
		s.groups++
		if s.top == nil && g.Level == s.level {
			s.top = &f.Groups[i]
		}
	}
	return s
}

func (s status) word() string {
	if s.level == record.LevelNone {
		return "ok"
	}
	return s.level.String()
}

// Oneline writes f as a single line that starts with a status word: the
// highest problem level at or above min, or ok. It then counts each problem
// level and names the most frequent group of the highest one.
func Oneline(w io.Writer, f facts.Facts, color bool, min record.Level) error {
	r := &renderer{color: color, f: f, min: min}
	s := newStatus(f, min)
	records := fmt.Sprintf("%d %s", f.Input.Records, Plural("record", f.Input.Records))
	switch {
	case f.Input.Records == 0:
		r.line(fmt.Sprintf("%s  no records (%d %s read)", r.paint(dim, "ok"), f.Input.Lines, Plural("line", f.Input.Lines)))
	case s.level == record.LevelNone:
		r.line(fmt.Sprintf("%s  no %s in %s", r.paint(dim, "ok"), problemLevels(min), records))
	default:
		var counts []string
		for l := record.LevelFatal; l >= s.from; l-- {
			if n := f.Levels[l]; n > 0 {
				counts = append(counts, fmt.Sprintf("%d %s", n, Plural(l.String(), n)))
			}
		}
		grouped := strconv.Itoa(s.groups)
		if f.GroupsCapped {
			grouped += "+"
		}
		out := fmt.Sprintf("%s  %s in %s %s, %s",
			r.paint(headerStyle(s.level), s.word()), strings.Join(counts, ", "), grouped, Plural("group", s.groups), records)
		if s.top != nil {
			out += fmt.Sprintf("; top %s x%d %s", s.level, s.top.Count, r.place(s.top.First))
			if template := facts.CutTo(s.top.Template, onelineTemplate); template != "" {
				out += "  " + r.mask(Escape(template))
			}
		}
		r.line(out)
	}
	_, err := io.WriteString(w, r.b.String())
	return err
}

type statusDocument struct {
	Status       string     `json:"status"`
	Lines        int        `json:"lines"`
	Records      int        `json:"records"`
	Levels       jsonLevels `json:"levels"`
	Groups       int        `json:"groups"`
	GroupsCapped bool       `json:"groups_capped"`
	Top          *jsonGroup `json:"top"`
}

// OnelineJSON writes the one-line status of f as one compact JSON document
// ending in a newline. Levels are whole counts, and top is the full group,
// with its template uncut.
func OnelineJSON(w io.Writer, f facts.Facts, min record.Level) error {
	s := newStatus(f, min)
	doc := statusDocument{
		Status:       s.word(),
		Lines:        f.Input.Lines,
		Records:      f.Input.Records,
		Levels:       levels(f.Levels),
		Groups:       s.groups,
		GroupsCapped: f.GroupsCapped,
	}
	if s.top != nil {
		g := group(f.Sources, *s.top)
		doc.Top = &g
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(doc)
}
