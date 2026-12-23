package report_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/scoutbin/digest/test/testutil"
)

const (
	schemaPath = "../../schema/digest-1.schema.json"
	goldenDir  = "../examples/testdata"

	levels  = `{"fatal":0,"error":1,"warn":0,"info":2,"debug":0,"trace":0,"none":0}`
	input   = `{"lines":3,"records":3,"continuations":0,"unrecognized":0,"truncated":0,"binary":false,"formats":{"json":3,"logfmt":0,"text":0}}`
	group   = `{"level":"error","template":"x <num>","count":1,"sample":"x 1","first":{"source":"-","line":1},"last":{"source":"-","line":1},"earliest":null,"latest":null}`
	timeObj = `{"earliest":"2026-01-01T00:00:00.000Z","latest":"2026-01-01T00:01:00.000Z","span_seconds":60,"per_minute":3,"untimed":0}`
)

func compileSchema(t *testing.T) *testutil.Schema {
	t.Helper()
	data, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatal(err)
	}
	s, err := testutil.CompileSchema(data)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func document(sources, time, groups, extra string) string {
	return `{"input":` + input + `,"sources":` + sources + `,"levels":` + levels + `,"time":` + time + `,"groups":` + groups + `,"groups_capped":false,"ungrouped":0` + extra + `}`
}

func TestSchemaDocuments(t *testing.T) {
	testcases := []struct {
		name  string
		doc   string
		valid bool
	}{
		{"untimed single source", document(`[]`, `null`, `[`+group+`]`, ``), true},
		{"timed with a rate", document(`[]`, timeObj, `[]`, ``), true},
		{"timed with a zero span", document(`[]`, strings.Replace(strings.Replace(timeObj, `"per_minute":3`, `"per_minute":null`, 1), `"span_seconds":60`, `"span_seconds":0`, 1), `[]`, ``), true},
		{"several sources", document(`[{"path":"a.log","lines":1,"records":1,"levels":`+levels+`}]`, `null`, `[]`, ``), true},
		{"group with timestamps", document(`[]`, timeObj, `[`+strings.Replace(strings.Replace(group, `"earliest":null`, `"earliest":"2026-01-01T00:00:00.000Z"`, 1), `"latest":null`, `"latest":"2026-01-01T00:00:00.000Z"`, 1)+`]`, ``), true},
		{"missing key", strings.Replace(document(`[]`, `null`, `[]`, ``), `"ungrouped":0`, `"x":0`, 1), false},
		{"unknown level in a group", document(`[]`, `null`, `[`+strings.Replace(group, `"error"`, `"panic"`, 1)+`]`, ``), false},
		{"timestamp without milliseconds", document(`[]`, strings.Replace(timeObj, `00:00:00.000Z`, `00:00:00Z`, 1), `[]`, ``), false},
		{"time without per_minute", document(`[]`, strings.Replace(timeObj, `"per_minute":3,`, ``, 1), `[]`, ``), false},
		{"group with a zero count", document(`[]`, `null`, `[`+strings.Replace(group, `"count":1`, `"count":0`, 1)+`]`, ``), false},
	}
	s := compileSchema(t)
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			err := s.Validate([]byte(tc.doc))
			if tc.valid && err != nil {
				t.Fatalf("want valid, got %v", err)
			}
			if !tc.valid && err == nil {
				t.Fatal("want invalid, got none")
			}
		})
	}
}

func TestSchemaAcceptsGoldenReports(t *testing.T) {
	var files []string
	err := filepath.WalkDir(goldenDir, func(path string, d os.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(path, "expected.json") {
			files = append(files, path)
		}
		return err
	})
	if err != nil || len(files) == 0 {
		t.Fatalf("golden reports: %d found, err %v", len(files), err)
	}
	s := compileSchema(t)
	for _, path := range files {
		t.Run(filepath.ToSlash(strings.TrimPrefix(path, goldenDir+"/")), func(t *testing.T) {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.Validate(data); err != nil {
				t.Fatal(err)
			}
		})
	}
}
