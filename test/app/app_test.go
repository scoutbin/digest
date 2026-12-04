package app_test

import (
	"bytes"
	"os"
	"path/filepath"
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
