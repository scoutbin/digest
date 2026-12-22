package app_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/scoutbin/digest/internal/app"
	"github.com/scoutbin/spine"
	"github.com/scoutbin/spine/term"
)

const manifest = `{"name":"digest","repo":"scoutbin/digest","summary":"Turn logs into readable facts","license":"Apache-2.0"}`

const everyLevel = "level=fatal msg=a\nlevel=error msg=b\nlevel=warn msg=c\nlevel=info msg=d\nlevel=debug msg=e\nlevel=trace msg=f\n"

const readTime = 12 * time.Millisecond

// steppingClock advances by step on every call, so the first two calls are
// exactly step apart.
func steppingClock(step time.Duration) func() time.Time {
	now := time.Unix(0, 0)
	return func() time.Time {
		t := now
		now = now.Add(step)
		return t
	}
}

type result struct {
	code   int
	stdout string
	stderr string
}

func stdinWith(t *testing.T, content string) *os.File {
	t.Helper()
	path := filepath.Join(t.TempDir(), "stdin")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

func run(t *testing.T, stdin *os.File, args ...string) result {
	t.Helper()
	var stdout, stderr bytes.Buffer
	env := spine.Env{
		Stdout: &stdout,
		Stderr: &stderr,
		Detect: func(bool, bool) term.Mode { return term.Mode{} },
	}
	code := spine.RunWithDefault(spine.MustLoad([]byte(manifest)), env, args, app.Command(env, stdin, steppingClock(readTime)))
	return result{code, stdout.String(), stderr.String()}
}

func TestParseFailOn(t *testing.T) {
	testcases := []struct {
		value      string
		wantCode   int
		wantStderr string
	}{
		{value: "", wantCode: 0},
		{value: "fatal", wantCode: 1, wantStderr: "fail: 1 record at or above fatal (--fail-on fatal)\n"},
		{value: "ERROR", wantCode: 1, wantStderr: "fail: 2 records at or above error (--fail-on error)\n"},
		{value: "Warn", wantCode: 1, wantStderr: "fail: 3 records at or above warn (--fail-on warn)\n"},
		{value: "trace", wantCode: 1, wantStderr: "fail: 6 records at or above trace (--fail-on trace)\n"},
		{value: "warning", wantCode: 2, wantStderr: `error: invalid --fail-on "warning"`},
		{value: "err", wantCode: 2, wantStderr: `error: invalid --fail-on "err"`},
		{value: "none", wantCode: 2, wantStderr: `error: invalid --fail-on "none"`},
		{value: " error", wantCode: 2, wantStderr: `error: invalid --fail-on " error"`},
	}
	for _, tc := range testcases {
		t.Run(tc.value, func(t *testing.T) {
			res := run(t, stdinWith(t, everyLevel), "--fail-on", tc.value)
			if res.code != tc.wantCode {
				t.Errorf("exit code = %d, want %d\nstderr: %s", res.code, tc.wantCode, res.stderr)
			}
			if !strings.HasPrefix(res.stderr, tc.wantStderr) {
				t.Errorf("stderr = %q, want prefix %q", res.stderr, tc.wantStderr)
			}
		})
	}
}

func TestFailOnUnusualLines(t *testing.T) {
	testcases := []struct {
		name  string
		input string
	}{
		{name: "carriage return line endings", input: "2026-01-01T00:00:00Z INFO ok\r2026-01-01T00:00:01Z FATAL disk gone\r"},
		{name: "json line over the limit", input: `{"msg":"upload failed","body":"` + strings.Repeat("A", 1100000) + `","level":"fatal"}` + "\n"},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			res := run(t, stdinWith(t, tc.input), "--fail-on", "error")
			if res.code != 1 {
				t.Errorf("exit code = %d, want 1\nstderr: %s", res.code, res.stderr)
			}
		})
	}
}

func TestValidatePaths(t *testing.T) {
	testcases := []struct {
		name     string
		paths    []string
		wantCode int
	}{
		{name: "none"},
		{name: "files and one stdin", paths: []string{"a.log", "-", "b.log"}},
		{name: "same file twice", paths: []string{"a.log", "a.log"}},
		{name: "stdin twice", paths: []string{"-", "a.log", "-"}, wantCode: 2},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			for _, name := range []string{"a.log", "b.log"} {
				if err := os.WriteFile(name, nil, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			res := run(t, stdinWith(t, ""), tc.paths...)
			if res.code != tc.wantCode {
				t.Errorf("exit code = %d, want %d\nstderr: %s", res.code, tc.wantCode, res.stderr)
			}
			if tc.wantCode != 0 && !strings.HasPrefix(res.stderr, "error: '-' (stdin) can be given only once\n") {
				t.Errorf("stderr = %q", res.stderr)
			}
		})
	}
}

func TestSuggest(t *testing.T) {
	testcases := []struct {
		word string
		want string
	}{
		{word: "chekc", want: "check"},
		{word: "verison", want: "version"},
		{word: "hlep", want: "help"},
		{word: "app", want: ""},
		{word: "./chekc", want: ""},
		{word: "chekc.log", want: ""},
		{word: `dir\chekc`, want: ""},
	}
	for _, tc := range testcases {
		t.Run(tc.word, func(t *testing.T) {
			t.Chdir(t.TempDir())
			res := run(t, stdinWith(t, ""), tc.word)
			want := ""
			if tc.want != "" {
				want = "Did you mean 'digest " + tc.want + "'?\n"
			}
			got := ""
			if i := strings.Index(res.stderr, "Did you mean"); i >= 0 {
				got = res.stderr[i:]
			}
			if got != want {
				t.Errorf("hint for %q = %q, want %q", tc.word, got, want)
			}
		})
	}
}

func TestOpenEscapesPaths(t *testing.T) {
	dir := t.TempDir()
	testcases := []struct {
		name string
		path string
		want string
	}{
		{name: "plain", path: filepath.Join(dir, "web.lgo"), want: filepath.Join(dir, "web.lgo")},
		{name: "escape sequence", path: filepath.Join(dir, "\x1b[31mred.log"), want: dir + string(filepath.Separator) + `\x1b[31mred.log`},
		{name: "tab and newline", path: filepath.Join(dir, "a\tb\nc.log"), want: filepath.Join(dir, `a\tb\nc.log`)},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			res := run(t, stdinWith(t, ""), tc.path)
			if res.code != 2 {
				t.Fatalf("exit code = %d, want 2 for a missing path", res.code)
			}
			if want := "error: " + tc.want + ": "; !strings.HasPrefix(res.stderr, want) {
				t.Fatalf("stderr = %q, want prefix %q", res.stderr, want)
			}
		})
	}
}

func TestReadEscapesError(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "d\x1b[31m")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Skipf("control characters not allowed in file names: %v", err)
	}
	stdin, err := os.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()

	res := run(t, stdin)
	want := "error: -: read failed: read " + filepath.Join(filepath.Dir(dir), `d\x1b[31m`) + ": is a directory\n"
	if res.code != 2 || res.stderr != want {
		t.Fatalf("exit code = %d, stderr = %q, want exit code 2 and stderr %q", res.code, res.stderr, want)
	}
}

func TestReportsReadTime(t *testing.T) {
	res := run(t, stdinWith(t, everyLevel))
	if res.code != 0 {
		t.Fatalf("exit code = %d\nstderr: %s", res.code, res.stderr)
	}
	if !strings.HasSuffix(res.stdout, "\nread and parsed 1 file in 12 ms\n") {
		t.Errorf("stdout does not end with the read time:\n%s", res.stdout)
	}
}

const mixedGroups = "level=fatal msg=a\nlevel=error msg=b\nlevel=error msg=b\nlevel=warn msg=c\nlevel=info msg=d\n"

func TestLevelFilter(t *testing.T) {
	testcases := []struct {
		value      string
		wantGroups []string
		wantHuman  []string
		wantAbsent []string
	}{
		{"", []string{"fatal", "error", "warn"}, []string{"FATAL ", "ERROR ", "WARN "}, nil},
		{"warn", []string{"fatal", "error", "warn"}, []string{"FATAL ", "ERROR ", "WARN "}, nil},
		{"info", []string{"fatal", "error", "warn"}, []string{"FATAL ", "ERROR ", "WARN "}, nil},
		{"ERROR", []string{"fatal", "error"}, []string{"FATAL ", "ERROR "}, []string{"WARN "}},
		{"fatal", []string{"fatal"}, []string{"FATAL "}, []string{"ERROR ", "WARN "}},
	}
	for _, tc := range testcases {
		t.Run(tc.value, func(t *testing.T) {
			args := []string{"--level", tc.value}
			var doc struct {
				Levels map[string]int `json:"levels"`
				Groups []struct {
					Level string `json:"level"`
				} `json:"groups"`
			}
			res := run(t, stdinWith(t, mixedGroups), append(args, "--json")...)
			if res.code != 0 {
				t.Fatalf("json exit code = %d\nstderr: %s", res.code, res.stderr)
			}
			if err := json.Unmarshal([]byte(res.stdout), &doc); err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, g := range doc.Groups {
				got = append(got, g.Level)
			}
			slices.Sort(got)
			slices.Sort(tc.wantGroups)
			if !slices.Equal(got, tc.wantGroups) {
				t.Errorf("json groups = %v, want %v", got, tc.wantGroups)
			}
			if doc.Levels["fatal"] != 1 || doc.Levels["error"] != 2 || doc.Levels["warn"] != 1 || doc.Levels["info"] != 1 {
				t.Errorf("json levels changed: %v", doc.Levels)
			}

			res = run(t, stdinWith(t, mixedGroups), args...)
			if res.code != 0 {
				t.Fatalf("human exit code = %d\nstderr: %s", res.code, res.stderr)
			}
			for _, want := range tc.wantHuman {
				if !strings.Contains(res.stdout, "\n"+want) && !strings.HasPrefix(res.stdout, want) {
					t.Errorf("human output lacks %q:\n%s", want, res.stdout)
				}
			}
			for _, absent := range tc.wantAbsent {
				if strings.Contains(res.stdout, absent) {
					t.Errorf("human output has %q:\n%s", absent, res.stdout)
				}
			}
			if !strings.Contains(res.stdout, "levels:   fatal 1  error 2  warn 1  info 1  debug 0  trace 0  none 0") {
				t.Errorf("levels row changed:\n%s", res.stdout)
			}
		})
	}
}

func TestLevelFilterEmptyAndInvalid(t *testing.T) {
	testcases := []struct {
		name       string
		input      string
		level      string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{"nothing at or above", "level=warn msg=c\n", "error", 0, "no error or fatal records\n", ""},
		{"invalid name", everyLevel, "warning", 2, "", `error: invalid --level "warning"`},
		{"none is not a level", everyLevel, "none", 2, "", `error: invalid --level "none"`},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			res := run(t, stdinWith(t, tc.input), "--level", tc.level)
			if res.code != tc.wantCode {
				t.Errorf("exit code = %d, want %d", res.code, tc.wantCode)
			}
			if !strings.HasPrefix(res.stdout, tc.wantStdout) || (tc.wantStdout == "" && res.stdout != "") {
				t.Errorf("stdout = %q, want prefix %q", res.stdout, tc.wantStdout)
			}
			if !strings.HasPrefix(res.stderr, tc.wantStderr) {
				t.Errorf("stderr = %q, want prefix %q", res.stderr, tc.wantStderr)
			}
		})
	}
}

func TestFailOnIgnoresLevel(t *testing.T) {
	res := run(t, stdinWith(t, mixedGroups), "--level", "fatal", "--fail-on", "warn")
	if res.code != 1 || !strings.HasPrefix(res.stderr, "fail: 4 records at or above warn") {
		t.Errorf("exit code = %d, stderr = %q", res.code, res.stderr)
	}
}

func TestOneline(t *testing.T) {
	long := strings.Repeat("a", 70)
	testcases := []struct {
		name       string
		input      string
		args       []string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{"no records", "", nil, 0, "ok  no records (0 lines read)\n", ""},
		{"no problems", "level=info msg=a\nlevel=debug msg=b\n", nil, 0, "ok  no warn, error or fatal in 2 records\n", ""},
		{"warns only", "level=warn msg=\"slow call 12ms\"\nlevel=warn msg=\"slow call 40ms\"\nlevel=info msg=a\n", nil, 0,
			"warn  2 warns in 1 group, 3 records; top warn x2 -:1  slow call <num>\n", ""},
		{"several levels name the highest", "level=error msg=b\nlevel=error msg=b\nlevel=error msg=c\nlevel=fatal msg=a\nlevel=warn msg=d\n", nil, 0,
			"fatal  1 fatal, 3 errors, 1 warn in 4 groups, 5 records; top fatal x1 -:4  a\n", ""},
		{"top is the most frequent group", "level=error msg=b\nlevel=error msg=c\nlevel=error msg=c\n", nil, 0,
			"error  3 errors in 2 groups, 3 records; top error x2 -:2  c\n", ""},
		{"level drops lower levels", "level=warn msg=a\nlevel=error msg=b\n", []string{"--level", "error"}, 0,
			"error  1 error in 1 group, 2 records; top error x1 -:2  b\n", ""},
		{"level can leave nothing", "level=warn msg=a\n", []string{"--level", "error"}, 0, "ok  no error or fatal in 1 record\n", ""},
		{"long template is cut", "level=error msg=" + long + "\n", nil, 0,
			"error  1 error in 1 group, 1 record; top error x1 -:1  " + long[:57] + "...\n", ""},
		{"fail-on still applies", "level=error msg=b\n", []string{"--fail-on", "error"}, 1,
			"error  1 error in 1 group, 1 record; top error x1 -:1  b\n", "fail: 1 record at or above error"},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			res := run(t, stdinWith(t, tc.input), append([]string{"--oneline"}, tc.args...)...)
			if res.code != tc.wantCode {
				t.Errorf("exit code = %d, want %d", res.code, tc.wantCode)
			}
			if res.stdout != tc.wantStdout {
				t.Errorf("stdout = %q, want %q", res.stdout, tc.wantStdout)
			}
			if !strings.HasPrefix(res.stderr, tc.wantStderr) {
				t.Errorf("stderr = %q, want prefix %q", res.stderr, tc.wantStderr)
			}
		})
	}
}

func TestOnelineJSON(t *testing.T) {
	type location struct {
		Source string `json:"source"`
		Line   int    `json:"line"`
	}
	type group struct {
		Level    string   `json:"level"`
		Template string   `json:"template"`
		Count    int      `json:"count"`
		First    location `json:"first"`
	}
	type status struct {
		Status  string         `json:"status"`
		Lines   int            `json:"lines"`
		Records int            `json:"records"`
		Levels  map[string]int `json:"levels"`
		Groups  int            `json:"groups"`
		Top     *group         `json:"top"`
	}
	long := strings.Repeat("a", 70)
	testcases := []struct {
		name  string
		input string
		args  []string
		want  status
	}{
		{"no records", "", nil, status{Status: "ok"}},
		{"no problems", "level=info msg=a\n", nil, status{Status: "ok", Lines: 1, Records: 1}},
		{"highest level and its top group", "level=error msg=b\nlevel=error msg=b\nlevel=warn msg=c\n", nil,
			status{Status: "error", Lines: 3, Records: 3, Groups: 2, Top: &group{"error", "b", 2, location{"-", 1}}}},
		{"level raises the threshold", "level=warn msg=a\n", []string{"--level", "error"}, status{Status: "ok", Lines: 1, Records: 1}},
		{"template stays whole", "level=error msg=" + long + "\n", nil,
			status{Status: "error", Lines: 1, Records: 1, Groups: 1, Top: &group{"error", long, 1, location{"-", 1}}}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			res := run(t, stdinWith(t, tc.input), append([]string{"--oneline", "--json"}, tc.args...)...)
			if res.code != 0 {
				t.Fatalf("exit code = %d, stderr = %q", res.code, res.stderr)
			}
			if strings.Count(res.stdout, "\n") != 1 {
				t.Errorf("stdout is not one line: %q", res.stdout)
			}
			var got status
			if err := json.Unmarshal([]byte(res.stdout), &got); err != nil {
				t.Fatal(err)
			}
			got.Levels = nil
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("status = %+v, want %+v", got, tc.want)
			}
		})
	}
}
