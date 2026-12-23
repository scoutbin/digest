package examples_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the golden files")

var exampleNames = []string{"web-json", "worker-logfmt", "legacy-text", "mixed", "node-pino", "dotnet-console", "python-logging", "java-spring"}

var seeds = []uint64{1, 2, 3, 7, 42, 99, 1234, 20260301}

var binDir string

func TestMain(m *testing.M) {
	os.Exit(run(m))
}

func run(m *testing.M) int {
	dir, err := os.MkdirTemp("", "digest-examples-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer os.RemoveAll(dir)
	binDir = dir

	pkgs := []string{"."}
	for _, name := range exampleNames {
		pkgs = append(pkgs, "./test/generators/"+name)
	}
	build := exec.Command("go", append([]string{"build", "-o", dir + string(filepath.Separator)}, pkgs...)...)
	build.Dir = "../.."
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build failed: %v\n%s", err, out)
		return 1
	}
	return m.Run()
}

func binPath(name string) string {
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(binDir, name)
}

type digestRun struct {
	stdout []byte
	stderr string
	code   int
}

var readTimeLine = regexp.MustCompile(`(?m)^(read and parsed \d+ files? in )\d+( ms)$`)

func runDigest(t *testing.T, dir string, stdin []byte, args ...string) digestRun {
	t.Helper()
	cmd := exec.Command(binPath("digest"), args...)
	cmd.Dir = dir
	cmd.Stdin = bytes.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	code := 0
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatal(err)
		}
		code = exit.ExitCode()
	}
	return digestRun{readTimeLine.ReplaceAll(stdout.Bytes(), []byte("${1}<ms>${2}")), stderr.String(), code}
}

func digestStdin(t *testing.T, log []byte, args ...string) []byte {
	t.Helper()
	res := runDigest(t, "", log, args...)
	if res.code != 0 {
		t.Fatalf("digest %v: exit %d: %s", args, res.code, res.stderr)
	}
	return res.stdout
}

func generate(t *testing.T, name string, args ...string) (log []byte, truth any) {
	t.Helper()
	truthFile := filepath.Join(t.TempDir(), "truth.json")
	log, err := exec.Command(binPath(name), append(args, "-truth", truthFile)...).Output()
	if err != nil {
		t.Fatalf("%s %v: %v", name, args, err)
	}
	raw, err := os.ReadFile(truthFile)
	if err != nil {
		t.Fatal(err)
	}
	return log, decode(t, raw)
}

func decode(t *testing.T, raw []byte) any {
	t.Helper()
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, raw)
	}
	return v
}

func toAny(t *testing.T, v any) any {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return decode(t, raw)
}

func diff(path string, want, got any, out *[]string) {
	mismatch := func() { *out = append(*out, fmt.Sprintf("%s: want %#v, got %#v", path, want, got)) }
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			mismatch()
			return
		}
		keys := slices.Sorted(maps.Keys(w))
		for k := range g {
			if _, ok := w[k]; !ok {
				keys = append(keys, k)
			}
		}
		for _, k := range keys {
			diff(path+"."+k, w[k], g[k], out)
		}
	case []any:
		g, ok := got.([]any)
		if !ok {
			mismatch()
			return
		}
		if len(w) != len(g) {
			*out = append(*out, fmt.Sprintf("%s: want %d items, got %d", path, len(w), len(g)))
		}
		for i := range min(len(w), len(g)) {
			diff(fmt.Sprintf("%s[%d]", path, i), w[i], g[i], out)
		}
	default:
		if !reflect.DeepEqual(want, got) {
			mismatch()
		}
	}
}

func requireSameFacts(t *testing.T, want, got any) {
	t.Helper()
	var diffs []string
	diff("$", want, got, &diffs)
	if len(diffs) == 0 {
		return
	}
	const maxShown = 25
	more := len(diffs) - maxShown
	if more > 0 {
		diffs = append(diffs[:maxShown], fmt.Sprintf("... and %d more", more))
	}
	t.Errorf("%d differences:\n%s", len(diffs), strings.Join(diffs, "\n"))
}

func TestRealModeMatchesTruth(t *testing.T) {
	for _, name := range exampleNames {
		t.Run(name, func(t *testing.T) {
			log, truth := generate(t, name)
			requireSameFacts(t, truth, decode(t, digestStdin(t, log, "--json")))
		})
	}
}

func TestRandomModeMatchesTruth(t *testing.T) {
	for _, name := range exampleNames {
		for _, seed := range seeds {
			t.Run(fmt.Sprintf("%s/seed-%d", name, seed), func(t *testing.T) {
				log, truth := generate(t, name, "-seed", fmt.Sprint(seed))
				requireSameFacts(t, truth, decode(t, digestStdin(t, log, "--json")))
			})
		}
	}
}

func TestOutputIsDeterministic(t *testing.T) {
	for _, name := range exampleNames {
		t.Run(name, func(t *testing.T) {
			first, _ := generate(t, name)
			second, _ := generate(t, name)
			if !bytes.Equal(first, second) {
				t.Fatal("example log differs between runs")
			}
			for _, args := range [][]string{nil, {"--json"}} {
				if a, b := digestStdin(t, first, args...), digestStdin(t, second, args...); !bytes.Equal(a, b) {
					t.Errorf("digest %v output differs between runs", args)
				}
			}
		})
	}
}

func checkGolden(t *testing.T, path string, got []byte) {
	t.Helper()
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("golden %s missing: run 'go test ./test/examples -update' to create it", path)
	}
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(want, got) {
		t.Errorf("%s differs\n--- want\n%s\n--- got\n%s", path, want, got)
	}
}

var goldenOutputs = []struct{ file, flag string }{
	{"expected.txt", ""},
	{"expected.json", "--json"},
}

func TestRealModeGoldens(t *testing.T) {
	for _, name := range exampleNames {
		log, _ := generate(t, name)
		for _, out := range goldenOutputs {
			t.Run(name+"/"+out.file, func(t *testing.T) {
				var args []string
				if out.flag != "" {
					args = []string{out.flag}
				}
				checkGolden(t, filepath.Join("testdata", name, out.file), digestStdin(t, log, args...))
			})
		}
	}
}

var multiExamples = []string{"web-json", "worker-logfmt"}

func writeMultiLogs(t *testing.T) (dir string, paths []string, truths []any) {
	t.Helper()
	dir = t.TempDir()
	for _, name := range multiExamples {
		log, truth := generate(t, name)
		path := name + ".log"
		if err := os.WriteFile(filepath.Join(dir, path), log, 0o644); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
		truths = append(truths, truth)
	}
	return dir, paths, truths
}

func TestMultiFileGoldens(t *testing.T) {
	dir, paths, _ := writeMultiLogs(t)
	for _, out := range []struct{ file, flag string }{{"multi.txt", ""}, {"multi.json", "--json"}} {
		t.Run(out.file, func(t *testing.T) {
			args := paths
			if out.flag != "" {
				args = append([]string{out.flag}, paths...)
			}
			res := runDigest(t, dir, nil, args...)
			if res.code != 0 {
				t.Fatalf("exit %d: %s", res.code, res.stderr)
			}
			checkGolden(t, filepath.Join("testdata", out.file), res.stdout)
		})
	}
}

type loc struct {
	Source any `json:"source"`
	Line   int `json:"line"`
}

type group struct {
	Level    string  `json:"level"`
	Template string  `json:"template"`
	Count    int     `json:"count"`
	Sample   string  `json:"sample"`
	First    loc     `json:"first"`
	Last     loc     `json:"last"`
	Earliest *string `json:"earliest"`
	Latest   *string `json:"latest"`
}

type source struct {
	Path    string         `json:"path"`
	Lines   int            `json:"lines"`
	Records int            `json:"records"`
	Levels  map[string]int `json:"levels"`
}

type facts struct {
	Input struct {
		Lines         int            `json:"lines"`
		Records       int            `json:"records"`
		Continuations int            `json:"continuations"`
		Unrecognized  int            `json:"unrecognized"`
		Truncated     int            `json:"truncated"`
		Binary        bool           `json:"binary"`
		Formats       map[string]int `json:"formats"`
	} `json:"input"`
	Sources      []source       `json:"sources"`
	Levels       map[string]int `json:"levels"`
	Groups       []group        `json:"groups"`
	GroupsCapped bool           `json:"groups_capped"`
	Ungrouped    int            `json:"ungrouped"`
}

func parseFacts(t *testing.T, v any) facts {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var f facts
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

func mergeFacts(paths []string, parts []facts) facts {
	var merged facts
	merged.Input.Formats = map[string]int{}
	merged.Levels = map[string]int{}
	byKey := map[string]*group{}
	var order []string
	for i, part := range parts {
		in := &merged.Input
		in.Lines += part.Input.Lines
		in.Records += part.Input.Records
		in.Continuations += part.Input.Continuations
		in.Unrecognized += part.Input.Unrecognized
		in.Truncated += part.Input.Truncated
		for k, n := range part.Input.Formats {
			in.Formats[k] += n
		}
		for k, n := range part.Levels {
			merged.Levels[k] += n
		}
		merged.Ungrouped += part.Ungrouped
		merged.GroupsCapped = merged.GroupsCapped || part.GroupsCapped
		merged.Sources = append(merged.Sources, source{paths[i], part.Input.Lines, part.Input.Records, part.Levels})
		for _, g := range part.Groups {
			g.First.Source, g.Last.Source = paths[i], paths[i]
			key := g.Level + "\x00" + g.Template
			cur, ok := byKey[key]
			if !ok {
				byKey[key] = &g
				order = append(order, key)
				continue
			}
			cur.Count += g.Count
			cur.Last = g.Last
			cur.Earliest = earlier(cur.Earliest, g.Earliest)
			cur.Latest = later(cur.Latest, g.Latest)
		}
	}
	for _, key := range order {
		merged.Groups = append(merged.Groups, *byKey[key])
	}
	index := func(g group) int { return slices.Index(paths, g.First.Source.(string)) }
	slices.SortStableFunc(merged.Groups, func(a, b group) int {
		if a.Count != b.Count {
			return b.Count - a.Count
		}
		if index(a) != index(b) {
			return index(a) - index(b)
		}
		return a.First.Line - b.First.Line
	})
	return merged
}

func earlier(a, b *string) *string {
	if a == nil || (b != nil && *b < *a) {
		return b
	}
	return a
}

func later(a, b *string) *string {
	if a == nil || (b != nil && *b > *a) {
		return b
	}
	return a
}

func TestMultiFileAggregatesSources(t *testing.T) {
	dir, paths, truths := writeMultiLogs(t)
	var parts []facts
	for _, truth := range truths {
		parts = append(parts, parseFacts(t, truth))
	}
	res := runDigest(t, dir, nil, append([]string{"--json"}, paths...)...)
	if res.code != 0 {
		t.Fatalf("exit %d: %s", res.code, res.stderr)
	}
	want := mergeFacts(paths, parts)
	got := parseFacts(t, decode(t, res.stdout))
	requireSameFacts(t, toAny(t, want), toAny(t, got))
}

func failLine(truth any, level string, levels ...string) string {
	counts := truth.(map[string]any)["levels"].(map[string]any)
	n := 0
	for _, l := range levels {
		n += int(counts[l].(float64))
	}
	noun := "records"
	if n == 1 {
		noun = "record"
	}
	return fmt.Sprintf("fail: %d %s at or above %s (--fail-on %s)\n", n, noun, level, level)
}

func TestFailOn(t *testing.T) {
	log, truth := generate(t, "web-json")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "app.log"), log, 0o644); err != nil {
		t.Fatal(err)
	}

	testcases := []struct {
		name  string
		level string
		above []string
		json  bool
	}{
		{"error", "error", []string{"fatal", "error"}, false},
		{"fatal singular", "fatal", []string{"fatal"}, false},
		{"error json", "error", []string{"fatal", "error"}, true},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			base := []string{"app.log"}
			if tc.json {
				base = append(base, "--json")
			}
			plain := runDigest(t, dir, nil, base...)
			res := runDigest(t, dir, nil, append([]string{"--fail-on", tc.level}, base...)...)
			if res.code != 1 {
				t.Errorf("exit code: want 1, got %d", res.code)
			}
			if want := failLine(truth, tc.level, tc.above...); res.stderr != want {
				t.Errorf("stderr: want %q, got %q", want, res.stderr)
			}
			if !bytes.Equal(res.stdout, plain.stdout) {
				t.Error("stdout differs from the run without --fail-on")
			}
			if tc.json {
				decode(t, res.stdout)
			}
		})
	}
}

func TestUsageErrors(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}

	testcases := []struct {
		name       string
		args       []string
		stdin      string
		wantStderr string
		prefix     bool
	}{
		{"missing paths all reported", []string{"missing-a.log", "missing-b.log"}, "",
			"error: missing-a.log: no such file\nerror: missing-b.log: no such file\n", false},
		{"directory", []string{"sub"}, "", "error: sub: is a directory\n", false},
		{"mistyped command", []string{"chekc"}, "",
			"error: chekc: no such file\nDid you mean 'digest check'?\n", false},
		{"invalid fail-on", []string{"--fail-on", "warning", "x.log"}, "",
			"error: invalid --fail-on \"warning\": use fatal, error, warn, info, debug or trace\n", true},
		{"stdin twice", []string{"-", "-"}, "", "error: '-' (stdin) can be given only once\n", true},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			res := runDigest(t, dir, []byte(tc.stdin), tc.args...)
			if res.code != 2 {
				t.Errorf("exit code: want 2, got %d", res.code)
			}
			if len(res.stdout) != 0 {
				t.Errorf("stdout: want empty, got %q", res.stdout)
			}
			if tc.prefix && !strings.HasPrefix(res.stderr, tc.wantStderr) || !tc.prefix && res.stderr != tc.wantStderr {
				t.Errorf("stderr: want %q (prefix %t), got %q", tc.wantStderr, tc.prefix, res.stderr)
			}
		})
	}
}
