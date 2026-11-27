// Package record turns a source's bytes into log records.
package record

import (
	"slices"
	"time"
)

type Level uint8

// Levels ascend in severity, so the zero value is LevelNone and a threshold
// comparison never matches a record without a level.
const (
	LevelNone Level = iota
	LevelTrace
	LevelDebug
	LevelInfo
	LevelWarn
	LevelError
	LevelFatal
)

var levelNames = [...]string{"none", "trace", "debug", "info", "warn", "error", "fatal"}

func (l Level) String() string { return levelNames[l] }

type Format uint8

const (
	FormatText Format = iota
	FormatJSON
	FormatLogfmt
)

var formatNames = [...]string{"text", "json", "logfmt"}

func (f Format) String() string { return formatNames[f] }

// Kind is the JSON kind of a field value. Logfmt values are always KindString.
type Kind uint8

const (
	KindString Kind = iota
	KindNumber
	KindBool
	KindNull
	KindObject
	KindArray
)

// Field is one key and value of a JSON or logfmt record. Value is empty for
// null, object and array kinds.
type Field struct {
	Key   string
	Kind  Kind
	Value string
}

// Record is one log entry: a line and its continuation lines.
type Record struct {
	Line    int
	Format  Format
	Time    time.Time // UTC, zero when the record is untimed
	Level   Level
	Message string
	Fields  []Field // JSON and logfmt records, in input order

	// core indexes Fields for the time, level and message the record used, -1
	// when absent.
	core [3]int
}

// Extra returns the fields other than the ones the record's Time, Level and
// Message came from, in input order.
func (r Record) Extra() []Field {
	extra := make([]Field, 0, len(r.Fields))
	for i, f := range r.Fields {
		if !slices.Contains(r.core[:], i) {
			extra = append(extra, f)
		}
	}
	return extra
}

// Unrecognized reports a text record with neither a timestamp nor a level.
func (r Record) Unrecognized() bool {
	return r.Format == FormatText && r.Time.IsZero() && r.Level == LevelNone
}
