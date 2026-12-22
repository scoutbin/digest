// Package app is digest's command: it opens the sources, aggregates their
// facts and writes the report.
package app

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"time"

	"github.com/scoutbin/digest/internal/facts"
	"github.com/scoutbin/digest/internal/record"
	"github.com/scoutbin/digest/internal/report"
	"github.com/scoutbin/spine"
	"github.com/scoutbin/spine/cli"
	"github.com/scoutbin/spine/term"
)

const (
	stdinPath = "-"
	toolName  = "digest"
)

var errIsDir = errors.New("is a directory")

type app struct {
	env   spine.Env
	stdin *os.File
	now   func() time.Time
}

type source struct {
	path string
	file *os.File // nil for stdin
	size int64
}

// Command returns the action of the bare command. env supplies the streams and
// the terminal detection, stdin is the process input and now is the clock that
// times the read.
func Command(env spine.Env, stdin *os.File, now func() time.Time) *cli.Command {
	a := &app{env: env, stdin: stdin, now: now}
	return &cli.Command{
		Summary: "Turn logs into readable facts",
		Flags: []cli.Flag{
			{
				Name: "fail-on",
				Kind: cli.KindString,
				Help: "Exit 1 if any record is at or above this level: fatal, error, warn, info, debug, trace",
			},
			{
				Name: "level",
				Kind: cli.KindString,
				Help: "Show only groups at or above this level: fatal, error, warn, info, debug, trace",
			},
			{
				Name: "oneline",
				Kind: cli.KindBool,
				Help: "Print a one-line status: the highest problem level or ok, the counts and the top group",
			},
		},
		Args: []cli.Arg{{Name: "path", Variadic: true, Help: "Log files to read in order; none or '-' reads stdin"}},
		Run:  a.run,
	}
}

func (a *app) run(ctx *cli.Context) error {
	failOn, err := parseLevel("fail-on", ctx.String("fail-on"))
	if err != nil {
		return err
	}
	minLevel, err := parseLevel("level", ctx.String("level"))
	if err != nil {
		return err
	}
	jsonOut, oneline := ctx.Bool("json"), ctx.Bool("oneline")
	paths := ctx.Args()
	if err := validatePaths(paths); err != nil {
		return err
	}
	if len(paths) == 0 {
		if term.IsTerminal(a.stdin) {
			return &cli.UsageError{Kind: cli.MissingArgs, Msg: "no input: give a file path or pipe logs to stdin"}
		}
		paths = []string{stdinPath}
	}

	sources, ok := a.open(paths, ctx.CommandNames())
	defer closeAll(sources)
	if !ok {
		return &cli.ExitError{Code: 2}
	}

	mode := a.env.Detect(jsonOut, ctx.Bool("no-color"))
	f, err := a.read(term.NewReporter(a.env.Stderr, mode), sources)
	if err != nil {
		return err
	}

	w := bufio.NewWriter(a.env.Stdout)
	switch {
	case jsonOut && oneline:
		err = report.OnelineJSON(w, f, minLevel)
	case jsonOut:
		err = report.JSON(w, f, minLevel)
	case oneline:
		err = report.Oneline(w, f, mode.Color, minLevel)
	default:
		err = report.Human(w, f, mode.Color, minLevel)
	}
	if err == nil {
		err = w.Flush()
	}
	if err != nil {
		return err
	}

	if failOn == record.LevelNone {
		return nil
	}
	if n := atOrAbove(f.Levels, failOn); n > 0 {
		fmt.Fprintf(a.env.Stderr, "fail: %d %s at or above %s (--fail-on %s)\n", n, report.Plural("record", n), failOn, failOn)
		return &cli.ExitError{Code: 1}
	}
	return nil
}

// open opens every path and reports all failures, so one run shows every bad
// path. The returned sources are valid for closeAll even when ok is false.
func (a *app) open(paths, commands []string) (sources []source, ok bool) {
	ok = true
	hint := ""
	for i, p := range paths {
		if p == stdinPath {
			sources = append(sources, source{path: p})
			continue
		}
		file, size, err := openFile(p)
		if err != nil {
			ok = false
			fmt.Fprintf(a.env.Stderr, "error: %s: %s\n", report.Escape(p), openFailure(err))
			if i == 0 && errors.Is(err, fs.ErrNotExist) {
				hint = suggest(p, commands)
			}
			continue
		}
		sources = append(sources, source{path: p, file: file, size: size})
	}
	if hint != "" {
		fmt.Fprintf(a.env.Stderr, "Did you mean '%s %s'?\n", toolName, hint)
	}
	return sources, ok
}

func (a *app) read(rep term.Reporter, sources []source) (facts.Facts, error) {
	task := startProgress(rep, sources)
	start := a.now()
	agg := facts.New()
	var done int64
	for _, s := range sources {
		var r io.Reader = a.stdin
		if s.file != nil {
			r = s.file
		}
		if err := agg.Read(s.path, &countingReader{r: r, done: &done, task: task}); err != nil {
			task.Fail("Read failed")
			fmt.Fprintf(a.env.Stderr, "error: %s: read failed: %s\n", report.Escape(s.path), report.Escape(err.Error()))
			return facts.Facts{}, &cli.ExitError{Code: 2}
		}
	}
	elapsed := a.now().Sub(start)
	task.Done(doneMessage(sources))
	f := agg.Facts()
	f.Elapsed = elapsed
	return f, nil
}

func startProgress(rep term.Reporter, sources []source) term.Task {
	var total int64
	for _, s := range sources {
		if s.file == nil {
			return rep.Spin("Reading stdin")
		}
		total += s.size
	}
	return rep.Bar("Reading", total)
}

func doneMessage(sources []source) string {
	files := 0
	for _, s := range sources {
		if s.file != nil {
			files++
		}
	}
	noun := report.Plural("file", files)
	switch {
	case files == len(sources):
		return fmt.Sprintf("Read %d %s", files, noun)
	case files == 0:
		return "Read stdin"
	}
	return fmt.Sprintf("Read stdin and %d %s", files, noun)
}

type countingReader struct {
	r    io.Reader
	done *int64
	task term.Task
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	*c.done += int64(n)
	c.task.Update(*c.done)
	return n, err
}

func openFile(path string) (*os.File, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	info, err := f.Stat()
	if err == nil && info.IsDir() {
		err = errIsDir
	}
	if err != nil {
		f.Close()
		return nil, 0, err
	}
	return f, info.Size(), nil
}

// openFailure words an open error the same on every OS.
func openFailure(err error) string {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "no such file"
	case errors.Is(err, fs.ErrPermission):
		return "permission denied"
	case errors.Is(err, errIsDir):
		return "is a directory"
	}
	return "cannot open"
}

func closeAll(sources []source) {
	for _, s := range sources {
		if s.file != nil {
			s.file.Close()
		}
	}
}

func validatePaths(paths []string) error {
	stdin := 0
	for _, p := range paths {
		if p == stdinPath {
			stdin++
		}
	}
	if stdin > 1 {
		return &cli.UsageError{Kind: cli.TooManyArgs, Msg: "'-' (stdin) can be given only once"}
	}
	return nil
}

// parseLevel accepts only the canonical level names, case-insensitively. An
// empty value is record.LevelNone, which turns the flag off.
func parseLevel(flag, value string) (record.Level, error) {
	if value == "" {
		return record.LevelNone, nil
	}
	for l := record.LevelTrace; l <= record.LevelFatal; l++ {
		if strings.EqualFold(value, l.String()) {
			return l, nil
		}
	}
	return record.LevelNone, &cli.UsageError{
		Kind: cli.InvalidValue,
		Msg:  fmt.Sprintf("invalid --%s %q: use fatal, error, warn, info, debug or trace", flag, value),
	}
}

func atOrAbove(levels facts.Levels, from record.Level) int {
	n := 0
	for _, c := range levels[from:] {
		n += c
	}
	return n
}

// suggest returns the command closest to word within edit distance 2, or ""
// when word is a path or too far from every command.
func suggest(word string, commands []string) string {
	if strings.ContainsAny(word, `/\.`) {
		return ""
	}
	best, bestDist := "", 3
	for _, c := range commands {
		if d := editDistance(word, c); d < bestDist {
			best, bestDist = c, d
		}
	}
	return best
}

func editDistance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur := make([]int, len(rb)+1)
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(rb)]
}
