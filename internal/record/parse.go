package record

import (
	"bytes"
	"cmp"
	"encoding/json"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// clefTime is the time key of Serilog's compact format, which leaves out the
// level of an information event.
const clefTime = "@t"

var (
	timeKeys  = []string{"time", "ts", "timestamp", "@timestamp", clefTime, "asctime", "Timestamp"}
	levelKeys = []string{"level", "lvl", "severity", "log.level", "@l", "levelname", "LogLevel"}
	msgKeys   = []string{"msg", "message", "event", "@m", "@mt", "Message"}
)

var levelByName = map[string]Level{
	"fatal": LevelFatal, "critical": LevelFatal, "crit": LevelFatal, "panic": LevelFatal,
	"alert": LevelFatal, "emergency": LevelFatal, "emerg": LevelFatal, "ftl": LevelFatal, "crt": LevelFatal,
	"error": LevelError, "err": LevelError, "severe": LevelError, "failure": LevelError,
	"warn": LevelWarn, "warning": LevelWarn, "wrn": LevelWarn,
	"info": LevelInfo, "inf": LevelInfo, "information": LevelInfo, "informational": LevelInfo, "notice": LevelInfo,
	"debug": LevelDebug, "dbg": LevelDebug,
	"trace": LevelTrace, "trc": LevelTrace, "verbose": LevelTrace, "vrb": LevelTrace, "finer": LevelTrace, "finest": LevelTrace, "silly": LevelTrace,
}

// colonLevelByName holds the .NET console and java.util.logging names, which
// are levels only directly before a colon.
var colonLevelByName = map[string]Level{
	"fail": LevelError, "dbug": LevelDebug, "trce": LevelTrace,
	"config": LevelInfo, "fine": LevelDebug,
}

// fieldLevelByName holds winston's http level, which is a level in JSON and
// logfmt values but not in text, where http is an ordinary word.
var fieldLevelByName = map[string]Level{"http": LevelInfo}

// httpPrefix is winston's simple format for an http line.
const httpPrefix = "http: "

// sdLevels maps the sd-daemon priority digit of a `<N>` prefix to a level.
var sdLevels = [...]Level{
	LevelFatal, LevelFatal, LevelFatal, LevelError, LevelWarn, LevelInfo, LevelInfo, LevelDebug,
}

var levelByNumber = map[string]Level{
	"60": LevelFatal, "50": LevelError, "40": LevelWarn,
	"30": LevelInfo, "20": LevelDebug, "10": LevelTrace,
}

const dateLen = len("2006-01-02")

// maxFieldsHint bounds the field slice sized from a count of key separators.
const maxFieldsHint = 32

// timeLayouts is keyed by the byte after the date.
var timeLayouts = map[byte][]string{
	'T': {"2006-01-02T15:04:05Z07:00", "2006-01-02T15:04:05Z0700", "2006-01-02T15:04:05Z07", "2006-01-02T15:04:05"},
	' ': {"2006-01-02 15:04:05Z07:00", "2006-01-02 15:04:05Z0700", "2006-01-02 15:04:05Z07", "2006-01-02 15:04:05"},
}

// Both stamp patterns end at a blank, a glued pipe or the end of the text. The
// date-time one captures the stamp without that terminator.
var (
	dateTimeStamp = regexp.MustCompile(`^(\d{4}[-/]\d{2}[-/]\d{2}[T ]\d{2}:\d{2}:\d{2}(?:[.,]\d{1,18})?(?:Z|[+-]\d{2}(?::?\d{2})?| [+-]\d{2}:?\d{2})?(?: (?:UTC|GMT))?)(?:[ \t|]|$)`)
	clockStamp    = regexp.MustCompile(`^\d{2}:\d{2}:\d{2}(?:[.,]\d{1,18})?(?:[ \t|]|$)`)
)

var epochText = regexp.MustCompile(`^\+?(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?$`)

const (
	maxEpochMillis = 253402300799999 // 9999-12-31T23:59:59.999Z
	minEpochMillis = 946684800000    // 2000-01-01T00:00:00Z
	maxEpochDigits = 15              // integer digits of maxEpochMillis
	maxEpochLen    = 64
	// Clamping the exponent keeps the digit shift cheap. With at most maxEpochLen
	// characters, any exponent beyond this limit already decides the outcome.
	maxEpochExp = 100
	// Seconds and milliseconds are told apart by magnitude: above 1e11 is
	// milliseconds, and 1e11 has this many integer digits.
	epochMillisDigits = 12
)

// julLayout is the stamp of java.util.logging's SimpleFormatter. The longest
// form has a two digit day and hour.
const (
	julLayout = "Jan 2, 2006 3:04:05 PM"
	julMinLen = len("Mar 1, 2026 1:00:00 AM")
	julMaxLen = len("Mar 01, 2026 12:00:00 PM")
)

var streamTags = []string{"stdout F ", "stderr F "}

const (
	maxGroup   = 64 // bytes of a bracketed group, brackets included
	maxLead    = 2  // units before a stamp
	maxFillers = 3  // fillers before a level
)

var maxLevelName = func() int {
	longest := 0
	for _, names := range []map[string]Level{levelByName, colonLevelByName} {
		for name := range names {
			longest = max(longest, len(name))
		}
	}
	return longest
}()

// Parse detects the format of one line and parses it. An indented line is text.
func Parse(line string) Record {
	if rec, ok := parseStructured(line); ok {
		return rec
	}
	return parseText(line)
}

// parseStructured reads s as JSON, else as logfmt. Text that starts with a
// blank is not structured.
func parseStructured(s string) (Record, bool) {
	if isIndented(s) {
		return Record{}, false
	}
	if strings.HasPrefix(s, "{") {
		if rec, ok := parseJSON(s); ok {
			return rec, true
		}
	}
	return parseLogfmt(s)
}

func isIndented(line string) bool {
	return line != "" && (line[0] == ' ' || line[0] == '\t')
}

func parseJSON(line string) (Record, bool) {
	dec := json.NewDecoder(strings.NewReader(line))
	dec.UseNumber()
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return Record{}, false
	}
	fields := make([]Field, 0, min(strings.Count(line, `":`), maxFieldsHint))
	var logLevel *Field
	var val jsonValue
	for dec.More() {
		tok, err := dec.Token()
		key, isKey := tok.(string)
		if err != nil || !isKey {
			return Record{}, false
		}
		if key == "log" && logLevel == nil {
			var v any
			if err := dec.Decode(&v); err != nil {
				return Record{}, false
			}
			fields = append(fields, jsonField(key, v))
			if obj, ok := v.(map[string]any); ok {
				if level, ok := obj["level"]; ok {
					f := jsonField("log.level", level)
					logLevel = &f
				}
			}
			continue
		}
		if err := dec.Decode(&val); err != nil {
			return Record{}, false
		}
		fields = append(fields, val.field(key))
	}
	if _, err := dec.Token(); err != nil {
		return Record{}, false
	}
	if _, err := dec.Token(); err != io.EOF {
		return Record{}, false
	}
	return newRecord(FormatJSON, fields, logLevel), true
}

// recoverCut takes the level and message of a JSON line that was cut at the
// line limit, which no longer parses. head is the kept start of the line and
// tail the end of the part that was cut off. A key anywhere in them counts, so
// a match inside a string value may raise the level.
func recoverCut(rec *Record, head, tail string) {
	if level := cutLevel(head, tail); level != LevelNone {
		rec.Level = level
	}
	for _, key := range msgKeys {
		for off := 0; ; {
			f, next, ok := nextKeyValue(head, off, key)
			if !ok {
				break
			}
			if f.Kind == KindString {
				rec.Message = f.Value
				return
			}
			off = next
		}
	}
}

// cutLevel returns the level of the first level key that has one in head or
// tail.
func cutLevel(head, tail string) Level {
	for _, key := range levelKeys {
		for _, part := range [...]string{head, tail} {
			for off := 0; ; {
				f, next, ok := nextKeyValue(part, off, key)
				if !ok {
					break
				}
				if level := fieldLevel(f); level != LevelNone {
					return level
				}
				off = next
			}
		}
	}
	return LevelNone
}

// nextKeyValue finds `"key": value` in s from off on, where the value is a
// string or a number, and returns the offset after it.
func nextKeyValue(s string, off int, key string) (Field, int, bool) {
	const space = " \t\r\n"
	quoted := `"` + key + `"`
	for {
		i := strings.Index(s[off:], quoted)
		if i < 0 {
			return Field{}, 0, false
		}
		off += i + len(quoted)
		rest, ok := strings.CutPrefix(strings.TrimLeft(s[off:], space), ":")
		if !ok {
			continue
		}
		rest = strings.TrimLeft(rest, space)
		switch {
		case strings.HasPrefix(rest, `"`):
			q, err := strconv.QuotedPrefix(rest)
			if err != nil {
				continue
			}
			v, err := strconv.Unquote(q)
			if err != nil {
				continue
			}
			return Field{key, KindString, v}, len(s) - len(rest) + len(q), true
		case rest != "" && isDigit(rest[0]):
			n := len(rest) - len(strings.TrimLeft(rest, "0123456789."))
			return Field{key, KindNumber, rest[:n]}, len(s) - len(rest) + n, true
		}
	}
}

// jsonValue receives a value as its raw text, which spares decoding nested
// values into maps and slices that are discarded.
type jsonValue struct{ raw []byte }

func (v *jsonValue) UnmarshalJSON(b []byte) error {
	v.raw = b
	return nil
}

func (v *jsonValue) field(key string) Field {
	b := v.raw
	switch b[0] {
	case '"':
		if bytes.IndexByte(b, '\\') < 0 && utf8.Valid(b) {
			return Field{key, KindString, string(b[1 : len(b)-1])}
		}
		var s string
		_ = json.Unmarshal(b, &s)
		return Field{key, KindString, s}
	case 't', 'f':
		return Field{key, KindBool, string(b)}
	case 'n':
		return Field{Key: key, Kind: KindNull}
	case '{':
		return Field{Key: key, Kind: KindObject}
	case '[':
		return Field{Key: key, Kind: KindArray}
	}
	return Field{key, KindNumber, string(b)}
}

func jsonField(key string, v any) Field {
	switch v := v.(type) {
	case string:
		return Field{key, KindString, v}
	case json.Number:
		return Field{key, KindNumber, v.String()}
	case bool:
		return Field{key, KindBool, strconv.FormatBool(v)}
	case nil:
		return Field{Key: key, Kind: KindNull}
	case map[string]any:
		return Field{Key: key, Kind: KindObject}
	default:
		return Field{Key: key, Kind: KindArray}
	}
}

func parseLogfmt(line string) (Record, bool) {
	var fields []Field
	for rest := strings.TrimLeft(line, " "); rest != ""; rest = strings.TrimLeft(rest, " ") {
		eq := strings.IndexByte(rest, '=')
		if eq <= 0 || strings.ContainsAny(rest[:eq], " \t\"") {
			return Record{}, false
		}
		key := rest[:eq]
		rest = rest[eq+1:]
		var value string
		if strings.HasPrefix(rest, `"`) {
			quoted, err := strconv.QuotedPrefix(rest)
			if err != nil {
				return Record{}, false
			}
			if value, err = strconv.Unquote(quoted); err != nil {
				return Record{}, false
			}
			rest = rest[len(quoted):]
			if rest != "" && rest[0] != ' ' {
				return Record{}, false
			}
		} else {
			end := strings.IndexByte(rest, ' ')
			if end < 0 {
				end = len(rest)
			}
			value, rest = rest[:end], rest[end:]
		}
		fields = append(fields, Field{Key: key, Kind: KindString, Value: value})
	}
	if find(fields, levelKeys) < 0 && find(fields, msgKeys) < 0 {
		return Record{}, false
	}
	return newRecord(FormatLogfmt, fields, nil), true
}

// newRecord builds a record from its fields. logLevel is the level of a JSON
// log object. It ranks as a log.level key after all top-level keys, so a
// top-level log.level wins over it, and it is not one of the fields.
func newRecord(format Format, fields []Field, logLevel *Field) Record {
	for i, f := range fields {
		fields[i].Value = stripColorString(f.Value)
	}
	rec := Record{Format: format, Fields: fields}
	keyed := fields
	if logLevel != nil {
		logLevel.Value = stripColorString(logLevel.Value)
		keyed = append(slices.Clip(fields), *logLevel)
	}
	timeAt, levelAt, msgAt := find(fields, timeKeys), find(keyed, levelKeys), find(fields, msgKeys)
	rec.core = [3]int{timeAt, levelAt, msgAt}
	if timeAt >= 0 {
		rec.Time = inRange(fieldTime(fields[timeAt], format == FormatLogfmt))
	}
	if levelAt >= 0 {
		rec.Level = fieldLevel(keyed[levelAt])
	} else if find(fields, []string{clefTime}) >= 0 {
		rec.Level = LevelInfo
	}
	if msgAt >= 0 {
		rec.Message = fields[msgAt].Value
	}
	return rec
}

// find returns the index of the first field matching the earliest key of keys,
// or -1.
func find(fields []Field, keys []string) int {
	for _, key := range keys {
		for i, f := range fields {
			if f.Key == key {
				return i
			}
		}
	}
	return -1
}

func fieldLevel(f Field) Level {
	switch f.Kind {
	case KindString:
		return parseFieldLevel(f.Value)
	case KindNumber:
		return levelByNumber[f.Value]
	}
	return LevelNone
}

func fieldTime(f Field, epochStrings bool) time.Time {
	switch f.Kind {
	case KindNumber:
		return epoch(f.Value)
	case KindString:
		if t, ok := parseTime(f.Value); ok {
			return t
		}
		if epochStrings {
			return epoch(f.Value)
		}
	}
	return time.Time{}
}

// inRange leaves out-of-range times untimed so an unset clock cannot distort
// the span and rate.
func inRange(t time.Time) time.Time {
	if ms := t.UnixMilli(); ms < minEpochMillis || ms > maxEpochMillis {
		return time.Time{}
	}
	return t
}

func parseLevel(name string) Level {
	return lookupLevel(name, nil)
}

// parseFieldLevel reads the level value of a JSON or logfmt field.
func parseFieldLevel(name string) Level {
	return lookupLevel(name, fieldLevelByName)
}

// parseColonLevel reads a level name that is followed by a colon.
func parseColonLevel(name string) Level {
	return lookupLevel(name, colonLevelByName)
}

// lookupLevel finds name in levelByName, then in extra.
func lookupLevel(name string, extra map[string]Level) Level {
	if len(name) > maxLevelName {
		return LevelNone
	}
	name = strings.ToLower(name)
	return cmp.Or(levelByName[name], extra[name])
}

// parseTime reads an ISO 8601 date-time and reports whether s is one, whatever
// its year. The value is rewritten to the layouts' form first: a slash date, an
// offset after a space and a trailing UTC or GMT are all normalized.
func parseTime(s string) (time.Time, bool) {
	s = normalizeTime(s)
	if len(s) <= dateLen {
		return time.Time{}, false
	}
	for _, layout := range timeLayouts[s[dateLen]] {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC().Truncate(time.Millisecond), true
		}
	}
	return time.Time{}, false
}

func epoch(s string) time.Time {
	if len(s) > maxEpochLen || !epochText.MatchString(s) {
		return time.Time{}
	}
	mantissa, exponent := strings.TrimPrefix(s, "+"), ""
	if i := strings.IndexAny(mantissa, "eE"); i >= 0 {
		mantissa, exponent = mantissa[:i], mantissa[i+1:]
	}
	exp, _ := strconv.Atoi(exponent) // out-of-range exponents saturate
	exp = max(-maxEpochExp, min(exp, maxEpochExp))

	whole, fraction, _ := strings.Cut(mantissa, ".")
	all := whole + fraction
	digits := strings.TrimLeft(all, "0")
	if digits == "" {
		return time.UnixMilli(0).UTC()
	}
	// point is the number of integer digits of the value once leading zeros are dropped.
	point := len(whole) + exp - (len(all) - len(digits))
	if point > maxEpochDigits {
		return time.Time{}
	}

	shift := point
	seconds := point < epochMillisDigits || point == epochMillisDigits && strings.TrimRight(digits, "0") == "1"
	if seconds {
		shift += 3
	}
	var ms int64
	if shift > 0 {
		digits += strings.Repeat("0", max(0, shift-len(digits)))
		ms, _ = strconv.ParseInt(digits[:shift], 10, 64)
		// A seconds value is often a binary float, so the nearest millisecond is
		// the logged one. A milliseconds value is cut.
		if seconds && shift < len(digits) && digits[shift] >= '5' {
			ms++
		}
	}
	if ms > maxEpochMillis {
		return time.Time{}
	}
	return time.UnixMilli(ms).UTC()
}

func normalizeTime(s string) string {
	if strings.HasSuffix(s, " UTC") || strings.HasSuffix(s, " GMT") {
		s = s[:len(s)-len(" UTC")]
	}
	// Only an offset with minutes follows a space: " +hhmm" or " +hh:mm".
	if i := strings.LastIndexByte(s, ' '); i >= 0 && (len(s)-i == 6 || len(s)-i == 7) && (s[i+1] == '+' || s[i+1] == '-') {
		s = s[:i] + s[i+1:]
	}
	if len(s) > 7 && s[4] == '/' && s[7] == '/' {
		b := []byte(s)
		b[4], b[7] = '-', '-'
		s = string(b)
	}
	return s
}

// parseText reads the text header of a line. The message is always a suffix of
// the trimmed line.
func parseText(line string) Record {
	indented := isIndented(line)
	line = strings.TrimSpace(line)
	if !indented {
		if rec, ok := parsePrefixLevel(line); ok {
			return rec
		}
	}
	rec := Record{Format: FormatText}
	t, lvl, rest, stamped := findStamp(line)
	if stamped && lvl == LevelNone && !indented {
		if payload, ok := parsePayload(rest, t); ok {
			return payload
		}
	}
	rec.Time = t
	var header string
	if lvl == LevelNone {
		lvl, rest, header = findLevel(rest, stamped)
	}
	rec.Level = lvl
	if lvl != LevelNone {
		rest = cutTail(header, dropSeparator(rest))
	}
	rec.Message = strings.TrimSpace(rest)
	return rec
}

// parsePrefixLevel reads a line that starts with a level that is not part of
// the usual header: the sd-daemon priority `<N>` that systemd services write,
// and winston's lowercase `http: `.
func parsePrefixLevel(line string) (Record, bool) {
	if len(line) > 3 && line[0] == '<' && '0' <= line[1] && line[1] <= '7' && line[2] == '>' && line[3] != ' ' && line[3] != '\t' {
		return Record{Level: sdLevels[line[1]-'0'], Message: line[3:]}, true
	}
	if rest, ok := strings.CutPrefix(line, httpPrefix); ok {
		return Record{Level: LevelInfo, Message: strings.TrimLeft(rest, " \t")}, true
	}
	return Record{}, false
}

// parsePayload reads the text after a collector's timestamp as a JSON or logfmt
// record, without a leading stream tag. The payload's time wins over the stamp's.
func parsePayload(rest string, stamp time.Time) (Record, bool) {
	for _, tag := range streamTags {
		if after, ok := strings.CutPrefix(rest, tag); ok {
			rest = after
			break
		}
	}
	rec, ok := parseStructured(rest)
	if ok && rec.Time.IsZero() {
		rec.Time = stamp
	}
	return rec, ok
}

// findStamp looks for a stamp at the start of line, or after a lead of up to
// maxLead fillers or levels. It returns the stamp's time, the level of the
// lead or of the stamp group, and the text after the stamp. Without a stamp
// the lead does not count and rest is the whole line.
func findStamp(line string) (t time.Time, lvl Level, rest string, stamped bool) {
	rest = line
	for lead := 0; ; lead++ {
		if t, groupLvl, after, ok := readStamp(rest); ok {
			return t, cmp.Or(lvl, groupLvl), after, true
		}
		if lead == maxLead {
			return time.Time{}, LevelNone, line, false
		}
		if l, after := readLevel(rest, true); l != LevelNone {
			lvl, rest = cmp.Or(lvl, l), after
		} else if after, ok := cutFiller(rest, true); ok {
			rest = after
		} else {
			return time.Time{}, LevelNone, line, false
		}
	}
}

// readStamp reads a stamp at the start of s, bare or in a group. A group may
// also carry a level after the stamp. A clock is a stamp without a time.
func readStamp(s string) (time.Time, Level, string, bool) {
	if s == "" {
		return time.Time{}, LevelNone, "", false
	}
	if isDigit(s[0]) {
		t, end, ok := matchStamp(s)
		return t, LevelNone, strings.TrimLeft(s[end:], " \t"), ok
	}
	if t, end, ok := matchJULStamp(s); ok {
		return inRange(t), LevelNone, strings.TrimLeft(s[end:], " \t"), true
	}
	unit, rest, group := cutUnit(s)
	if !group {
		return time.Time{}, LevelNone, "", false
	}
	content := groupContent(unit)
	if content == "" || !isDigit(content[0]) {
		return time.Time{}, LevelNone, "", false
	}
	t, end, ok := matchStamp(content)
	if !ok {
		return time.Time{}, LevelNone, "", false
	}
	lvl := LevelNone
	if tail := content[end:]; tail != "" {
		if lvl = parseLevel(tail); lvl == LevelNone || content[end-1] != ' ' {
			return time.Time{}, LevelNone, "", false
		}
	}
	return t, lvl, rest, true
}

// matchStamp reads a date-time or clock at the start of s and returns where
// the text after it starts. The time is zero for a clock and for a date-time
// outside the supported range, which is still a stamp.
func matchStamp(s string) (t time.Time, end int, ok bool) {
	if m := dateTimeStamp.FindStringSubmatchIndex(s); m != nil {
		t, ok = parseTime(s[:m[3]])
		return inRange(t), m[1], ok
	}
	if m := clockStamp.FindStringIndex(s); m != nil {
		_, err := time.Parse("15:04:05", s[:len("15:04:05")])
		return time.Time{}, m[1], err == nil
	}
	return time.Time{}, 0, false
}

// matchJULStamp reads the stamp of java.util.logging's SimpleFormatter at the
// start of s, such as `Mar 01, 2026 12:00:00 PM`, and returns where the text
// after it starts. It ends at a blank or the end of s.
func matchJULStamp(s string) (t time.Time, end int, ok bool) {
	if len(s) < julMinLen || s[0] < 'A' || s[0] > 'Z' || s[3] != ' ' || !isDigit(s[4]) {
		return time.Time{}, 0, false
	}
	window := min(len(s), julMaxLen)
	for range 4 {
		i := strings.IndexByte(s[end:window], ' ')
		if i < 0 {
			return time.Time{}, 0, false
		}
		end += i + 1
	}
	end += len("PM")
	if end > len(s) || end < len(s) && s[end] != ' ' && s[end] != '\t' {
		return time.Time{}, 0, false
	}
	t, err := time.Parse(julLayout, s[:end])
	return t, end, err == nil
}

// findLevel reads the level at the start of s, or after at most maxFillers
// fillers. It returns the text after the level, or s when there is none, and
// the header text it read up to there.
func findLevel(s string, stamped bool) (lvl Level, rest, header string) {
	rest = s
	for fillers := 0; ; fillers++ {
		if lvl, after := readLevel(rest, stamped); lvl != LevelNone {
			return lvl, after, s[:len(s)-len(after)]
		}
		after, ok := cutFiller(rest, stamped)
		if !ok || fillers == maxFillers {
			return LevelNone, s, ""
		}
		rest = after
	}
}

// readLevel reads a level at the start of s and returns the text after it. A
// level followed by a colon may have the message glued to it, and on a stamped
// line a channel before it and a glued pipe after it. Without a stamp, a bare token only counts as a
// canonical name in any case or an alias in upper case, so prose such as "Alert
// sent to ops" stays a message.
func readLevel(s string, stamped bool) (Level, string) {
	unit, rest, group := cutUnit(s)
	if group {
		return parseLevel(groupContent(unit)), rest
	}
	colon := strings.IndexByte(unit, ':')
	if bar := strings.IndexByte(unit, '|'); stamped && bar > 0 && (colon < 0 || bar < colon) {
		return parseLevel(unit[:bar]), strings.TrimLeft(s[bar+1:], " \t")
	}
	if colon >= 0 {
		name := unit[:colon]
		if stamped {
			name = name[strings.LastIndexByte(name, '.')+1:]
		}
		return parseColonLevel(name), strings.TrimLeft(s[colon+1:], " \t")
	}
	lvl := parseLevel(unit)
	if lvl != LevelNone && !stamped && !strings.EqualFold(unit, lvl.String()) && unit != strings.ToUpper(unit) {
		return LevelNone, ""
	}
	return lvl, rest
}

// cutFiller drops a leading filler: a group, a separator, or a token followed
// by a separator. Without a stamp only groups are fillers.
func cutFiller(s string, stamped bool) (string, bool) {
	unit, rest, group := cutUnit(s)
	if group {
		return rest, true
	}
	if !stamped {
		return s, false
	}
	next, _, _ := cutUnit(rest)
	if isSeparator(unit) || isSeparator(next) {
		return rest, true
	}
	return s, false
}

// cutTail drops the per-process or per-thread text after the level that would
// otherwise split groups, and returns rest when it is not one of these shapes.
// header is the text up to and including the level.
func cutTail(header, rest string) string {
	switch {
	case strings.HasSuffix(header, ":"):
		return cutGluedLogger(rest)
	case rest != "" && isDigit(rest[0]):
		return cutSpringTail(rest)
	}
	return cutLoggerDash(rest, hasThreadBefore(header))
}

// hasThreadBefore reports whether the header has a group before the level
// token, as logback writes the thread.
func hasThreadBefore(header string) bool {
	unit, rest, group := cutUnit(header)
	return group && unit[0] == '[' && rest != ""
}

// cutGluedLogger drops the `name:` of Python's basicConfig, which follows a
// level colon without a blank.
func cutGluedLogger(rest string) string {
	name, message, ok := strings.Cut(rest, ":")
	if !ok || !isLogger(name) || strings.HasPrefix(message, "//") {
		return rest
	}
	return message
}

// cutSpringTail drops `<pid> --- [<app>] [<thread>] <logger> :` of Spring
// Boot's console format.
func cutSpringTail(rest string) string {
	pid, after, _ := cutUnit(rest)
	marker, after, _ := cutUnit(after)
	if strings.Trim(pid, "0123456789") != "" || marker != "---" {
		return rest
	}
	groups := 0
	for ; groups < 2; groups++ {
		unit, next, group := cutUnit(after)
		if !group || unit[0] != '[' {
			break
		}
		after = next
	}
	if groups == 0 {
		return rest
	}
	logger, after, group := cutUnit(after)
	if group || logger == "" {
		return rest
	}
	if colon, message, _ := cutUnit(after); colon == ":" {
		return message
	}
	return rest
}

// cutLoggerDash drops `[<thread>] <logger> -` and `[<thread>] <logger> --` of
// log4j2 and logback patterns. The thread is a group after the level, or one
// that came before it.
func cutLoggerDash(rest string, threadBefore bool) string {
	after := rest
	if unit, next, group := cutUnit(rest); group && unit[0] == '[' {
		after = next
	} else if !threadBefore {
		return rest
	}
	logger, after, group := cutUnit(after)
	if group || !isLogger(logger) {
		return rest
	}
	if sep, message, _ := cutUnit(after); sep == "-" || sep == "--" {
		return message
	}
	return rest
}

// isLogger reports whether s is a logger name: identifier characters, `.` and
// `$`.
func isLogger(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !isDigit(c) && (c|0x20 < 'a' || c|0x20 > 'z') && c != '_' && c != '.' && c != '$' {
			return false
		}
	}
	return s != ""
}

func dropSeparator(s string) string {
	if unit, rest, _ := cutUnit(s); isSeparator(unit) {
		return rest
	}
	return s
}

// cutUnit cuts one token off the start of s. A group counts as one token.
func cutUnit(s string) (unit, rest string, group bool) {
	if end := groupEnd(s); end > 0 {
		return s[:end], strings.TrimLeft(s[end:], " \t"), true
	}
	end := strings.IndexAny(s, " \t")
	if end < 0 {
		return s, "", false
	}
	return s[:end], strings.TrimLeft(s[end:], " \t"), false
}

// groupEnd returns the length of the group at the start of s, or 0. A group
// ends at its first closing bracket and is followed by a blank, the end of s,
// or a single colon and then a blank or the end of s.
func groupEnd(s string) int {
	if s == "" {
		return 0
	}
	var closer byte
	switch s[0] {
	case '[':
		closer = ']'
	case '(':
		closer = ')'
	case '<':
		closer = '>'
	default:
		return 0
	}
	end := strings.IndexByte(s[:min(len(s), maxGroup)], closer) + 1
	if end == 0 {
		return 0
	}
	if end < len(s) && s[end] == ':' {
		end++
	}
	if end < len(s) && s[end] != ' ' && s[end] != '\t' {
		return 0
	}
	return end
}

func groupContent(unit string) string {
	unit = strings.TrimSuffix(unit, ":")
	return strings.TrimSpace(unit[1 : len(unit)-1])
}

func isSeparator(token string) bool {
	return token != "" && len(token) <= 3 && strings.Trim(token, "-|:>") == ""
}

func isDigit(c byte) bool { return '0' <= c && c <= '9' }
