package record

import (
	"bufio"
	"bytes"
	"io"
	"strings"
	"unicode/utf8"
)

const (
	maxLine = 1 << 20
	// tailSize is how much of the end of a cut line is kept. Loggers write
	// metadata such as the level and the time after the payload, and a few KiB
	// holds them.
	tailSize = 4 << 10
	bom      = "\xEF\xBB\xBF"
)

// Stats describes what a Reader has consumed so far. Lines includes blank lines.
// Binary is set when the content is not plain text.
type Stats struct {
	Lines         int
	Continuations int
	Truncated     int
	Binary        bool
}

// Reader streams the records of one source. Memory is bounded by the line limit.
type Reader struct {
	br         *bufio.Reader
	buf        []byte
	tail       []byte // end of the cut-off part of the last line read
	cut        bool   // the last line read was cut at maxLine
	stats      Stats
	pending    Record
	hasPending bool
	continued  bool // the pending record has a continuation line
	traceback  bool // the last unindented line was a Python traceback header
	crash      crashLine
	owner      owner
}

// crashLine is the place of the next line in a Node.js crash report: the header
// is followed by a source line, an optional caret line, a blank line and the
// error line.
type crashLine uint8

const (
	crashNone crashLine = iota
	crashSource
	crashCaret
	crashError
)

// owner is what the pending record takes besides indented lines and exception
// lines.
type owner uint8

const (
	ownerNone      owner = iota
	ownerTraceback       // an uncaught Python traceback, whose final exception line is its message
	ownerJUL             // a java.util.logging stamp line, followed by its level line
	ownerGoPanic         // a Go panic, followed by its goroutine dump
)

// action is what a line does with the pending record.
type action uint8

const (
	actRead  action = iota // the line is a record of its own, as parsed
	actJoin                // the line is a continuation of the pending record
	actFinal               // a continuation that is the final exception line of an uncaught Python traceback
	actLevel               // a continuation that is the level line of a java.util.logging record
	actBegin               // the line is a record of its own, as described by a start
)

// start describes a record that begins with an exception or a crash.
type start struct {
	level   Level
	owner   owner
	message string // replaces the parsed message when not empty
}

const (
	tracebackHeader = "Traceback (most recent call last):"
	handlingChain   = "During handling of the above exception, another exception occurred:"
	causeChain      = "The above exception was the direct cause of the following exception:"
	threadPrefix    = `Exception in thread "`
	unhandledPrefix = "Unhandled exception. "
	panicPrefix     = "panic: "
)

func NewReader(r io.Reader) *Reader {
	return &Reader{br: bufio.NewReaderSize(r, 64<<10)}
}

func (r *Reader) Stats() Stats { return r.stats }

// Next returns the next record, or io.EOF after the last one.
func (r *Reader) Next() (Record, error) {
	for {
		line, err := r.readLine()
		if err == io.EOF && r.hasPending {
			r.hasPending = false
			return r.pending, nil
		}
		if err != nil {
			return Record{}, err
		}
		if r.stats.Lines == 1 {
			line = strings.TrimPrefix(line, bom)
		}
		if strings.TrimSpace(line) == "" {
			// A Python exception line may follow a blank line after a traceback header, and a Node crash error line one after the caret line; Node crash source and caret lines never do.
			switch r.crash {
			case crashSource:
				r.crash = crashNone
			case crashCaret:
				r.crash = crashError
			}
			continue
		}
		indented := isIndented(line)
		trimmed := strings.TrimRight(line, " \t")
		act, begin := r.classify(trimmed, indented)
		if r.hasPending && (indented || act != actRead && act != actBegin) {
			r.stats.Continuations++
			r.join(act, line, trimmed)
			continue
		}
		rec := Parse(line)
		if r.cut && rec.Format == FormatText && strings.HasPrefix(line, "{") {
			recoverCut(&rec, line, string(r.tail))
		}
		r.owner = ownerNone
		switch {
		case act == actBegin:
			rec.Level, r.owner = begin.level, begin.owner
			if begin.message != "" {
				rec.Message = begin.message
			}
		case isJULHeader(rec, trimmed):
			r.owner = ownerJUL
		}
		rec.Line = r.stats.Lines
		prev, hadPrev := r.pending, r.hasPending
		r.pending, r.hasPending, r.continued = rec, true, false
		if hadPrev {
			return prev, nil
		}
	}
}

// join adds a continuation line to the pending record. A plain indented line
// may complete a category line, and the lines that end a Python traceback or
// follow a java.util.logging stamp line give the record its message and level.
func (r *Reader) join(act action, line, trimmed string) {
	switch act {
	case actFinal:
		r.pending.Message = trimmed
	case actLevel:
		level := Parse(line)
		r.pending.Level, r.pending.Message = level.Level, level.Message
	}
	if !r.continued {
		r.continued = true
		if act == actRead {
			r.pending.Message = completeCategory(r.pending, line)
		}
	}
}

// completeCategory returns the message of rec given its first continuation
// line. A category line is a leveled text record whose message is one token
// ending in an event id such as [14]. The continuation line carries its
// message, as .NET's console logger writes it.
func completeCategory(rec Record, continuation string) string {
	if rec.Format != FormatText || rec.Level == LevelNone || !isCategory(rec.Message) {
		return rec.Message
	}
	return rec.Message + " " + strings.TrimSpace(continuation)
}

func isCategory(message string) bool {
	if !strings.HasSuffix(message, "]") || strings.ContainsAny(message, " \t") {
		return false
	}
	open := strings.LastIndexByte(message, '[')
	if open < 0 {
		return false
	}
	id := message[open+1 : len(message)-1]
	return id != "" && strings.Trim(id, "0123456789") == ""
}

// classify tells what line does with the pending record and moves the
// traceback, crash and owner state past it. An exception line joins the record
// before it as a continuation does. A line that begins a record on its own
// comes with the record's level.
func (r *Reader) classify(line string, indented bool) (action, start) {
	crash, owner := r.crash, r.owner
	r.crash = crashNone
	if owner == ownerJUL {
		r.owner = ownerNone
	}
	if crash == crashSource {
		r.crash = crashCaret
		return actJoin, start{}
	}
	if crash == crashCaret && strings.Trim(line, "^ \t") == "" {
		r.crash = crashError
		return actJoin, start{}
	}
	if indented {
		return actRead, start{}
	}
	traceback := r.traceback
	r.traceback = false
	if owner == ownerJUL && isJULLevel(line) {
		return actLevel, start{}
	}
	name, named := exceptionName(line)
	jsError := named && isJSError(name, line)
	switch {
	case (crash == crashCaret || crash == crashError) && jsError:
		return actBegin, start{level: LevelFatal}
	case traceback && named && isPythonName(name):
		if owner == ownerTraceback {
			return actFinal, start{}
		}
		return actJoin, start{}
	}
	switch line {
	case tracebackHeader:
		r.traceback = true
		if r.hasPending && r.pending.Level >= LevelError {
			return actJoin, start{}
		}
		return actBegin, start{level: LevelError, owner: ownerTraceback}
	case handlingChain, causeChain, "}", "]", "},", "],":
		return actJoin, start{}
	}
	if isCrashHeader(line) {
		r.crash = crashSource
		return actJoin, start{}
	}
	if cause, ok := strings.CutPrefix(line, "Caused by: "); ok {
		name, named := exceptionName(cause)
		if named && hasExceptionSuffix(name, false) {
			return actJoin, start{}
		}
		return actRead, start{}
	}
	if version, ok := strings.CutPrefix(line, "Node.js v"); ok {
		if version != "" && isDigit(version[0]) && strings.Trim(version, "0123456789.") == "" {
			return actJoin, start{}
		}
		return actRead, start{}
	}
	if begin, ok := exceptionStart(line); ok {
		return actBegin, begin
	}
	switch {
	case owner == ownerGoPanic && isGoDump(line):
		return actJoin, start{}
	case jsError:
		if r.hasPending && r.pending.Level >= LevelError {
			return actJoin, start{}
		}
		return actBegin, start{level: LevelError}
	case named && hasExceptionSuffix(name, true):
		return actJoin, start{}
	}
	return actRead, start{}
}

// exceptionStart reports a line that begins a record of its own with the
// exception of a Java thread, a .NET host or a Go panic. An uncaught exception
// in the main thread is fatal, and one in another thread is an error.
func exceptionStart(line string) (start, bool) {
	if rest, ok := strings.CutPrefix(line, threadPrefix); ok {
		thread, exception, ok := strings.Cut(rest, `" `)
		if _, named := exceptionName(exception); ok && named {
			level := LevelError
			if thread == "main" {
				level = LevelFatal
			}
			return start{level: level, message: exception}, true
		}
	}
	if exception, ok := strings.CutPrefix(line, unhandledPrefix); ok {
		if _, named := exceptionName(exception); named {
			return start{level: LevelFatal, message: exception}, true
		}
	}
	if message, ok := strings.CutPrefix(line, panicPrefix); ok && message != "" {
		return start{level: LevelFatal, owner: ownerGoPanic}, true
	}
	return start{}, false
}

// isCrashHeader reports a file and line such as /app/src/server.js:42.
func isCrashHeader(line string) bool {
	end := len(line)
	for end > 0 && isDigit(line[end-1]) {
		end--
	}
	if end == len(line) || end == 0 || line[end-1] != ':' {
		return false
	}
	file := line[:end-1]
	return (strings.HasSuffix(file, ".js") || strings.HasSuffix(file, ".mjs") || strings.HasSuffix(file, ".cjs")) &&
		!strings.ContainsAny(file, " \t")
}

func isPythonName(name string) bool {
	return !strings.Contains(name, "$") && parseColonLevel(name) == LevelNone
}

// isJSError reports a line that starts with the name of a built-in JavaScript
// error and a colon, where name is the identifier at the start of line.
func isJSError(name, line string) bool {
	switch name {
	case "Error", "TypeError", "RangeError", "SyntaxError", "ReferenceError", "EvalError", "URIError", "AggregateError":
		return strings.HasPrefix(line[len(name):], ":")
	}
	return false
}

// hasExceptionSuffix reports whether the last identifier of name ends in
// Exception, Error or Throwable. A qualified name has two or more identifiers.
func hasExceptionSuffix(name string, qualified bool) bool {
	dot := strings.LastIndexByte(name, '.')
	if qualified && dot < 0 {
		return false
	}
	last := name[dot+1:]
	return strings.HasSuffix(last, "Exception") || strings.HasSuffix(last, "Error") || strings.HasSuffix(last, "Throwable")
}

// isJULHeader reports the stamp line of java.util.logging's SimpleFormatter,
// which has the source class and method and no level.
func isJULHeader(rec Record, line string) bool {
	if rec.Format != FormatText || rec.Level != LevelNone || rec.Time.IsZero() || strings.Count(rec.Message, " ") > 1 || strings.Contains(rec.Message, "\t") {
		return false
	}
	_, _, ok := matchJULStamp(line)
	return ok
}

// isJULLevel reports the level line of java.util.logging's SimpleFormatter.
func isJULLevel(line string) bool {
	name, message, ok := strings.Cut(line, ":")
	if !ok || message != "" && message[0] != ' ' {
		return false
	}
	switch name {
	case "SEVERE", "WARNING", "INFO", "CONFIG", "FINE", "FINER", "FINEST":
		return true
	}
	return false
}

// isGoDump reports a line of the goroutine dump after a Go panic: a signal
// line, a goroutine header, a function call line, the creator of a goroutine
// or the exit status.
func isGoDump(line string) bool {
	switch {
	case strings.HasPrefix(line, "[signal "):
		return strings.HasSuffix(line, "]")
	case strings.HasPrefix(line, "goroutine "):
		return len(line) > len("goroutine ") && isDigit(line[len("goroutine ")]) && strings.HasSuffix(line, "]:")
	case strings.HasPrefix(line, "created by "):
		return true
	case strings.HasPrefix(line, "exit status "):
		status := line[len("exit status "):]
		return strings.Trim(status, "0123456789") == ""
	}
	open := strings.IndexByte(line, '(')
	return open > 0 && line[len(line)-1] == ')' && !strings.ContainsAny(line[:open], " \t")
}

// exceptionName returns the name at the start of line, identifiers joined by
// '.', when it is the whole line or is followed by ':' and then a space or the
// end of the line.
func exceptionName(line string) (string, bool) {
	end := 0
	for end < len(line) && isNameByte(line[end]) {
		end++
	}
	name, rest := line[:end], line[end:]
	if rest != "" && rest != ":" && !strings.HasPrefix(rest, ": ") {
		return "", false
	}
	for id := range strings.SplitSeq(name, ".") {
		if id == "" || isDigit(id[0]) {
			return "", false
		}
	}
	return name, true
}

func isNameByte(c byte) bool {
	return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || isDigit(c) || c == '_' || c == '$' || c == '.'
}

// readLine returns one line without its terminator and color codes, cut at
// maxLine bytes. A line ends at \n, \r\n or a lone \r. For a cut line, tail holds the last
// tailSize bytes of what was cut off.
func (r *Reader) readLine() (string, error) {
	r.buf, r.tail, r.cut = r.buf[:0], r.tail[:0], false
	for {
		if r.br.Buffered() == 0 {
			if _, err := r.br.Peek(1); err != nil {
				if err == io.EOF && len(r.buf) > 0 {
					break
				}
				return "", err
			}
		}
		data, _ := r.br.Peek(r.br.Buffered())
		end, ended := len(data), false
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			end, ended = i, true
		}
		if i := bytes.IndexByte(data[:end], '\r'); i >= 0 {
			end, ended = i, true
		}
		r.keep(data[:end])
		if !ended {
			r.br.Discard(end)
			continue
		}
		cr := data[end] == '\r'
		r.br.Discard(end + 1)
		if next, err := r.br.Peek(1); cr && err == nil && next[0] == '\n' {
			r.br.Discard(1)
		}
		break
	}
	r.stats.Lines++
	if r.stats.Lines == 1 && isCompressed(r.buf) {
		r.stats.Binary = true
	}
	if r.cut {
		r.stats.Truncated++
	}
	r.buf, r.tail = stripColor(r.buf), stripColor(r.tail)
	if utf8.Valid(r.buf) {
		return string(r.buf), nil
	}
	return strings.ToValidUTF8(string(r.buf), "\uFFFD"), nil
}

// keep adds a piece of the current line to the line buffer up to maxLine bytes
// and the rest to the tail.
func (r *Reader) keep(piece []byte) {
	if !r.stats.Binary && bytes.IndexByte(piece, 0) >= 0 {
		r.stats.Binary = true
	}
	n := min(maxLine-len(r.buf), len(piece))
	r.buf = append(r.buf, piece[:n]...)
	piece = piece[n:]
	if len(piece) == 0 {
		return
	}
	r.cut = true
	r.tail = append(r.tail, piece[max(0, len(piece)-tailSize):]...)
	if len(r.tail) > tailSize {
		r.tail = r.tail[:copy(r.tail, r.tail[len(r.tail)-tailSize:])]
	}
}
