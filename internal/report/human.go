// Package report renders digest facts as the 80-column human summary or as JSON.
package report

import (
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/scoutbin/digest/internal/facts"
	"github.com/scoutbin/digest/internal/record"
)

const (
	width          = 80
	groupsPerLevel = 10
	valueCol       = 10
	levelCol       = 5
	sampleLead     = "e.g. "
	shortWindow    = 27
	fullWindow     = 51
	shortLayout    = "15:04:05.000"
	timeLayout     = "2006-01-02T15:04:05.000Z"
)

const (
	dim     = "\x1b[2m"
	red     = "\x1b[31m"
	boldRed = "\x1b[1;31m"
	yellow  = "\x1b[33m"
	reset   = "\x1b[0m"
)

var levelOrder = [...]record.Level{
	record.LevelFatal, record.LevelError, record.LevelWarn, record.LevelInfo,
	record.LevelDebug, record.LevelTrace, record.LevelNone,
}

var maskPattern = regexp.MustCompile(`\*+|<(?:num|id|str|ip|email|phone|iban|card|auth|jwt|userinfo|token|secret|personal)>`)

type renderer struct {
	b       strings.Builder
	color   bool
	f       facts.Facts
	countW  int
	windowW int
	short   bool
	min     record.Level
}

// Human writes the summary of f to w. Color adds ANSI decoration and does not
// change the layout. Groups below min are left out, and the totals stay whole.
func Human(w io.Writer, f facts.Facts, color bool, min record.Level) error {
	r := &renderer{color: color, f: f, min: min}
	if f.Input.Records == 0 {
		fmt.Fprintf(&r.b, "no records (%d %s read)\n", f.Input.Lines, Plural("line", f.Input.Lines))
	} else {
		r.groups()
		if len(f.Sources) > 1 {
			r.sources()
		}
		r.summary()
		r.notes()
		r.elapsed()
	}
	_, err := io.WriteString(w, r.b.String())
	return err
}

func (r *renderer) groups() {
	var byLevel [record.LevelFatal + 1][]facts.Group
	shown := 0
	for _, g := range r.f.Groups {
		if g.Level >= r.min {
			byLevel[g.Level] = append(byLevel[g.Level], g)
			shown++
		}
	}
	if shown == 0 {
		r.line("no " + problemLevels(r.min) + " records")
		return
	}
	r.short = r.f.Time == nil || sameDay(r.f.Time.Earliest, r.f.Time.Latest)
	r.windowW = fullWindow
	if r.short {
		r.windowW = shortWindow
	}
	for l := record.LevelFatal; l >= record.LevelWarn; l-- {
		for _, g := range byLevel[l][:min(len(byLevel[l]), groupsPerLevel)] {
			r.countW = max(r.countW, len(strconv.Itoa(g.Count)))
		}
	}
	for l := record.LevelFatal; l >= record.LevelWarn; l-- {
		if len(byLevel[l]) > 0 {
			r.level(l, byLevel[l])
		}
	}
}

// problemLevels names the levels that have groups at or above min, as in
// "warn, error or fatal".
func problemLevels(min record.Level) string {
	var names []string
	for l := max(min, record.LevelWarn); l <= record.LevelFatal; l++ {
		names = append(names, l.String())
	}
	last := len(names) - 1
	if last == 0 {
		return names[0]
	}
	return strings.Join(names[:last], ", ") + " or " + names[last]
}

func (r *renderer) level(l record.Level, groups []facts.Group) {
	r.section()
	records := r.f.Levels[l]
	r.line(fmt.Sprintf("%s  %d %s, %d %s",
		r.paint(headerStyle(l), strings.ToUpper(l.String())),
		records, Plural("record", records), len(groups), Plural("group", len(groups))))
	shown := groups[:min(len(groups), groupsPerLevel)]
	for _, g := range shown {
		r.group(g)
	}
	if rest := groups[len(shown):]; len(rest) > 0 {
		hidden := 0
		for _, g := range rest {
			hidden += g.Count
		}
		r.line(fmt.Sprintf("%s+%d more %s (%d %s), see --json",
			r.indent(), len(rest), Plural("group", len(rest)), hidden, Plural("record", hidden)))
	}
}

func (r *renderer) group(g facts.Group) {
	lead := fmt.Sprintf("%s  %*d  ", r.paint(headerStyle(g.Level), fmt.Sprintf("%-*s", levelCol, strings.ToUpper(g.Level.String()))), r.countW, g.Count)
	indent := r.indent()
	head := lead + r.place(g.First)
	if template := facts.Cut(g.Template); template != "" {
		head += "  " + r.mask(Escape(template))
	}
	r.line(head)

	window, loc := r.window(g), r.location(g)
	switch {
	case g.Earliest.IsZero():
		r.line(indent + loc)
	case len(indent)+r.windowW+2+utf8.RuneCountInString(loc) > width:
		r.line(indent + window)
		r.line(indent + loc)
	default:
		pad := strings.Repeat(" ", r.windowW-utf8.RuneCountInString(window))
		r.line(indent + window + pad + "  " + loc)
	}

	r.wrapped(indent+r.paint(dim, strings.TrimSpace(sampleLead))+" ", indent+strings.Repeat(" ", len(sampleLead)), g.Sample)
}

func (r *renderer) indent() string { return strings.Repeat(" ", levelCol+2+r.countW+2) }

func (r *renderer) window(g facts.Group) string {
	layout := timeLayout
	if r.short {
		layout = shortLayout
	}
	return timeRange(g.Earliest, g.Latest, layout)
}

func (r *renderer) location(g facts.Group) string {
	first := r.place(g.First)
	switch {
	case g.First == g.Last:
		return first
	case g.First.Source == g.Last.Source:
		return first + " → " + strconv.Itoa(g.Last.Line)
	}
	return first + " → " + r.place(g.Last)
}

func (r *renderer) place(l facts.Location) string {
	return Escape(r.f.Sources[l.Source].Path) + ":" + strconv.Itoa(l.Line)
}

func (r *renderer) sources() {
	r.section()
	r.line("sources:")
	heads := []string{"lines", "records"}
	for _, l := range levelOrder {
		heads = append(heads, l.String())
	}
	cells := make([][]int, len(r.f.Sources))
	widths := make([]int, len(heads))
	for i, h := range heads {
		widths[i] = len(h)
	}
	for i, s := range r.f.Sources {
		cells[i] = []int{s.Lines, s.Records}
		for _, l := range levelOrder {
			cells[i] = append(cells[i], s.Levels[l])
		}
		for j, n := range cells[i] {
			widths[j] = max(widths[j], len(strconv.Itoa(n)))
		}
	}
	head := make([]string, len(heads))
	for i, h := range heads {
		head[i] = fmt.Sprintf("%*s", widths[i], h)
	}
	r.line("  " + strings.Join(head, "  "))
	for i, s := range r.f.Sources {
		row := make([]string, len(cells[i]))
		for j, n := range cells[i] {
			text := strconv.Itoa(n)
			style := ""
			if j >= 2 {
				style = countStyle(levelOrder[j-2], n)
			}
			row[j] = strings.Repeat(" ", widths[j]-len(text)) + r.paint(style, text)
		}
		r.line("  " + Escape(s.Path))
		r.line("  " + strings.Join(row, "  "))
	}
}

func (r *renderer) summary() {
	r.section()
	in := r.f.Input
	records := fmt.Sprintf("%d in %d %s", in.Records, in.Lines, Plural("line", in.Lines))
	if in.Continuations > 0 {
		records += fmt.Sprintf(", %d continuation %s", in.Continuations, Plural("line", in.Continuations))
	}
	r.row("records:", records)
	r.row("formats:", fmt.Sprintf("json %d  logfmt %d  text %d",
		in.Formats[record.FormatJSON], in.Formats[record.FormatLogfmt], in.Formats[record.FormatText]))
	levels := make([]string, len(levelOrder))
	for i, l := range levelOrder {
		n := r.f.Levels[l]
		levels[i] = l.String() + " " + r.paint(countStyle(l, n), strconv.Itoa(n))
	}
	r.row("levels:", strings.Join(levels, "  "))

	t := r.f.Time
	if t == nil {
		r.row("time:", "no timestamps")
		return
	}
	r.row("time:", timeRange(t.Earliest, t.Latest, timeLayout))
	detail := "span " + span(t.Span)
	if t.Span.Milliseconds() != 0 {
		detail += fmt.Sprintf(", %.1f records/min", t.PerMinute)
	}
	r.row("", fmt.Sprintf("%s, %d untimed", detail, t.Untimed))
}

func (r *renderer) notes() {
	var notes []string
	if n := r.f.Input.Unrecognized; n > 0 {
		notes = append(notes, fmt.Sprintf("%d unrecognized %s (no timestamp or level)", n, Plural("record", n)))
	}
	if n := r.f.Input.Truncated; n > 0 {
		verb := "were"
		if n == 1 {
			verb = "was"
		}
		notes = append(notes, fmt.Sprintf("%d %s longer than 1 MiB %s cut", n, Plural("line", n), verb))
	}
	if r.f.GroupsCapped {
		notes = append(notes, fmt.Sprintf("group limit of %d reached, %d %s not grouped", len(r.f.Groups), r.f.Ungrouped, Plural("record", r.f.Ungrouped)))
	}
	if len(notes) == 0 {
		return
	}
	r.section()
	for i, n := range notes {
		label := ""
		if i == 0 {
			label = "notes:"
		}
		r.row(label, n)
	}
}

func (r *renderer) elapsed() {
	n := len(r.f.Sources)
	r.section()
	r.line(fmt.Sprintf("read and parsed %d %s in %d ms", n, Plural("file", n), r.f.Elapsed.Milliseconds()))
}

func (r *renderer) line(s string) {
	r.b.WriteString(s)
	r.b.WriteByte('\n')
}

func (r *renderer) section() {
	if r.b.Len() > 0 {
		r.b.WriteByte('\n')
	}
}

func (r *renderer) row(label, value string) {
	fmt.Fprintf(&r.b, "%-*s%s\n", valueCol, label, value)
}

func (r *renderer) wrapped(lead, indent, text string) {
	text = Escape(text)
	if text == "" {
		r.line(strings.TrimRight(lead, " "))
		return
	}
	for i, l := range wrap(text, width-len(indent)) {
		prefix := indent
		if i == 0 {
			prefix = lead
		}
		r.line(prefix + r.mask(l))
	}
}

func (r *renderer) paint(style, s string) string {
	if !r.color || style == "" || s == "" {
		return s
	}
	return style + s + reset
}

func (r *renderer) mask(s string) string {
	if !r.color {
		return s
	}
	return maskPattern.ReplaceAllStringFunc(s, func(m string) string { return r.paint(dim, m) })
}

func headerStyle(l record.Level) string {
	switch l {
	case record.LevelFatal:
		return boldRed
	case record.LevelError:
		return red
	}
	return yellow
}

func countStyle(l record.Level, n int) string {
	switch {
	case n == 0:
		return dim
	case l == record.LevelFatal || l == record.LevelError:
		return red
	case l == record.LevelWarn:
		return yellow
	}
	return ""
}

// Plural returns noun, pluralized with an s unless n is 1.
func Plural(noun string, n int) string {
	if n == 1 {
		return noun
	}
	return noun + "s"
}

func sameDay(a, b time.Time) bool {
	return a.UTC().Format(time.DateOnly) == b.UTC().Format(time.DateOnly)
}

func timeRange(first, last time.Time, layout string) string {
	from, to := first.UTC().Format(layout), last.UTC().Format(layout)
	if from == to {
		return from
	}
	return from + " → " + to
}

// span shows the largest non-zero unit and the next smaller one when non-zero,
// or milliseconds under one second.
func span(d time.Duration) string {
	ms := d.Milliseconds()
	switch {
	case ms == 0:
		return "0s"
	case ms < 1000:
		return fmt.Sprintf("0.%03ds", ms)
	}
	secs := ms / 1000
	units := [...]struct {
		n    int64
		unit string
	}{{secs / 86400, "d"}, {secs / 3600 % 24, "h"}, {secs / 60 % 60, "m"}, {secs % 60, "s"}}
	i := 0
	for units[i].n == 0 {
		i++
	}
	out := strconv.FormatInt(units[i].n, 10) + units[i].unit
	if i+1 < len(units) && units[i+1].n > 0 {
		out += " " + strconv.FormatInt(units[i+1].n, 10) + units[i+1].unit
	}
	return out
}

// wrap breaks s on spaces into lines of at most width runes. A token longer
// than width stays whole on its own line.
func wrap(s string, width int) []string {
	var lines []string
	var line string
	runes := 0
	for _, token := range strings.FieldsFunc(s, func(r rune) bool { return r == ' ' }) {
		n := utf8.RuneCountInString(token)
		switch {
		case runes == 0:
			line, runes = token, n
		case runes+1+n <= width:
			line, runes = line+" "+token, runes+1+n
		default:
			lines = append(lines, line)
			line, runes = token, n
		}
	}
	return append(lines, line)
}

// escaped reports whether r is a control, bidi control or line/paragraph
// separator rune, which can inject terminal sequences or reorder output.
func escaped(r rune) bool {
	return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) || unicode.In(r, unicode.Zl, unicode.Zp)
}

// Escape replaces control characters so a log cannot inject terminal sequences.
func Escape(s string) string {
	if !strings.ContainsFunc(s, escaped) {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\n':
			b.WriteString(`\n`)
		case r > 0xff && escaped(r):
			fmt.Fprintf(&b, `\u%04x`, r)
		case escaped(r):
			fmt.Fprintf(&b, `\x%02x`, r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
