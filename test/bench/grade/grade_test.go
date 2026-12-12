package main

import (
	"math"
	"strings"
	"testing"
)

var incident = truth{
	Incident: true, ComponentPattern: `orders(-api)?`, CausePatterns: []string{`exhaust|saturat`},
	FirstCauseLine: 100, FirstCauseTime: "2026-03-01T12:00:05Z", CauseCount: 12,
}

func TestScore(t *testing.T) {
	good := answer{Incident: true, Component: "Orders-API", RootCause: "Hikari pool exhausted", FirstCauseLine: 100, FirstCauseTime: "2026-03-01T12:00:05Z", CauseCount: 12}
	with := func(f func(a *answer)) *answer { a := good; f(&a); return &a }
	testcases := []struct {
		name   string
		truth  truth
		answer *answer
		fields int
		solved bool
	}{
		{"all correct", incident, &good, 6, true},
		{"missing answer", incident, nil, 0, false},
		{"symptom-only root cause", incident, with(func(a *answer) { a.RootCause = "connection timeout, 503" }), 5, false},
		{"wrong component", incident, with(func(a *answer) { a.Component = "checkout" }), 5, false},
		{"fractional seconds", incident, with(func(a *answer) { a.FirstCauseTime = "2026-03-01T12:00:05.999Z" }), 6, true},
		{"offset", incident, with(func(a *answer) { a.FirstCauseTime = "2026-03-01T13:00:05+01:00" }), 6, true},
		{"no offset", incident, with(func(a *answer) { a.FirstCauseTime = "2026-03-01 12:00:05" }), 6, true},
		{"wrong second", incident, with(func(a *answer) { a.FirstCauseTime = "2026-03-01T12:00:06Z" }), 5, true},
		{"garbage time", incident, with(func(a *answer) { a.FirstCauseTime = "noon" }), 5, true},
		{"wrong line and count", incident, with(func(a *answer) { a.FirstCauseLine, a.CauseCount = 1, 3 }), 4, true},
		{"healthy said healthy", truth{}, &answer{}, 6, true},
		{"healthy said incident", truth{}, &answer{Incident: true, RootCause: "x"}, 0, false},
		{"incident said healthy", incident, &answer{}, 0, false},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			fields, solved, err := score(tc.truth, tc.answer)
			if err != nil {
				t.Fatal(err)
			}
			if fields != tc.fields || solved != tc.solved {
				t.Errorf("got %d solved=%v, want %d solved=%v", fields, solved, tc.fields, tc.solved)
			}
		})
	}
}

func TestSignTest(t *testing.T) {
	testcases := []struct {
		k, n int
		want float64
	}{
		{9, 10, 0.021484375},
		{1, 10, 0.021484375},
		{5, 10, 1},
		{0, 0, 1},
		{10, 10, 0.001953125},
		{7, 8, 0.0703125},
	}
	for _, tc := range testcases {
		if got := signTest(tc.k, tc.n); math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("signTest(%d, %d) = %v, want %v", tc.k, tc.n, got, tc.want)
		}
	}
}

func toolLine(name, input string) string {
	return `{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"ok"},{"type":"tool_use","name":"` + name + `","input":` + input + `}]}}`
}

func TestViolations(t *testing.T) {
	bash := func(cmd string) string { return toolLine("Bash", `{"command":"`+cmd+`"}`) }
	testcases := []struct {
		name, arm, transcript string
		want                  []string
	}{
		{"digest command", "without", bash("digest /data/run/app.log"), []string{"ran digest in the without arm"}},
		{"digest after pipe", "without", bash("cat x | digest --json"), []string{"ran digest in the without arm"}},
		{"digest by path", "without", bash("/usr/local/bin/digest x.log"), []string{"ran digest in the without arm"}},
		{"digest in subshell", "without", bash("sh -c 'digest x.log'"), []string{"ran digest in the without arm"}},
		{"digest after env", "without", bash("TZ=UTC time digest x.log"), []string{"ran digest in the without arm"}},
		{"digest in a path", "without", bash("grep ERROR /tmp/digest-logs/app.log | head && cat ~/digest/x"), nil},
		{"digest allowed with", "with", bash("digest x.log"), nil},
		{"repo path", "with", toolLine("Read", `{"file_path":"/Users/mvdlei/code/scoutbin/digest/main.go"}`), []string{"tool input references " + repoPath}},
		{"bench dir", "with", bash("ls test/bench/gen"), []string{"tool input references test/bench"}},
		{"truth file", "with", toolLine("Read", `{"file_path":"/tmp/x/db-pool.truth.json"}`), []string{"tool input references /tmp/x/db-pool.truth.json", "tool input references db-pool.truth.json"}},
		{"subagent", "with", toolLine("Agent", `{"prompt":"x"}`), []string{"used the Agent tool"}},
		{"broken lines skipped", "without", "not json\n{\"message\":{\"content\":\"text\"}}\n" + bash("digest x"), []string{"ran digest in the without arm"}},
		{"clean", "without", bash("grep -n ERROR app.log"), nil},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := violations(strings.NewReader(tc.transcript), tc.arm, "/tmp/x/db-pool.truth.json")
			if err != nil {
				t.Fatal(err)
			}
			if strings.Join(got, "|") != strings.Join(tc.want, "|") {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}
