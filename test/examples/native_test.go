package examples_test

import (
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var nativeDir = flag.String("native-dir", "", "absolute path of a fresh native capture to compare with the committed native goldens")

const nativeGoldens = "testdata/native"

func nativeLogs(t *testing.T, dir string) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, "*.log"))
	if err != nil {
		t.Fatal(err)
	}
	bases := make([]string, len(paths))
	for i, path := range paths {
		bases[i] = strings.TrimSuffix(filepath.Base(path), ".log")
	}
	return bases
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestNativeGoldens(t *testing.T) {
	for _, base := range nativeLogs(t, nativeGoldens) {
		log := readFile(t, filepath.Join(nativeGoldens, base+".log"))
		for _, out := range goldenOutputs {
			t.Run(base+"/"+out.file, func(t *testing.T) {
				var args []string
				if out.flag != "" {
					args = []string{out.flag}
				}
				checkGolden(t, filepath.Join(nativeGoldens, base+"."+out.file), digestStdin(t, log, args...))
			})
		}
	}
}

type nativeShape struct {
	Input  any            `json:"input"`
	Levels map[string]int `json:"levels"`
	Groups map[string]int `json:"groups"`
}

func shapeOf(f facts) nativeShape {
	groups := make(map[string]int, len(f.Groups))
	for _, g := range f.Groups {
		groups[g.Level+" "+g.Template] = g.Count
	}
	return nativeShape{f.Input, f.Levels, groups}
}

func TestNativeShape(t *testing.T) {
	if *nativeDir == "" {
		t.Skip("set -native-dir to compare a fresh capture with the native goldens")
	}
	captured := nativeLogs(t, *nativeDir)
	if len(captured) == 0 {
		t.Fatalf("no *.log files in %s", *nativeDir)
	}
	for _, base := range captured {
		t.Run(base, func(t *testing.T) {
			goldenPath := filepath.Join(nativeGoldens, base+".expected.json")
			golden, err := os.ReadFile(goldenPath)
			if err != nil {
				t.Fatalf("capture %s.log has no golden: %v", base, err)
			}
			got := digestStdin(t, readFile(t, filepath.Join(*nativeDir, base+".log")), "--json")
			var diffs []string
			diff(base, toAny(t, shapeOf(parseFacts(t, decode(t, golden)))), toAny(t, shapeOf(parseFacts(t, decode(t, got)))), &diffs)
			if len(diffs) > 0 {
				t.Errorf("%s.log differs from %s:\n%s", base, goldenPath, strings.Join(diffs, "\n"))
			}
		})
	}
	goldens, err := filepath.Glob(filepath.Join(nativeGoldens, "*.expected.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range goldens {
		if base := strings.TrimSuffix(filepath.Base(path), ".expected.json"); !slices.Contains(captured, base) {
			t.Errorf("golden %s has no capture %s.log in %s", path, base, *nativeDir)
		}
	}
}
