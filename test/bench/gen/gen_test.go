package main

import (
	"bytes"
	"regexp"
	"strings"
	"testing"
)

type scenarioCase struct {
	name          string
	scale         float64
	causeMarker   string
	symptomMarker string
	goodAnswer    string
	symptomAnswer string
}

var scenarioCases = []scenarioCase{
	{"db-pool", 0.05, "Pool exhausted", "Connection is not available", "HikariCP pool exhausted by slow report queries", "connection timeouts and HTTP 503 from orders-api"},
	{"loud-decoy", 1, "migration lock held", "skipped: scheduler is paused", "scheduler lost leader election, migration lock held by another instance", "cache miss errors and skipped jobs"},
	{"disk-full", 1, "Failed to write spool segment", "spool not writable", "disk full: No space left on device in spool", "batch failures and consumer lag"},
}

func run(t *testing.T, name string, seed int64, scale float64) (string, truth) {
	t.Helper()
	var buf bytes.Buffer
	tr, err := generate(&buf, name, seed, scale)
	if err != nil {
		t.Fatal(err)
	}
	return buf.String(), tr
}

func TestScenarioTruthMatchesLog(t *testing.T) {
	for _, tc := range scenarioCases {
		t.Run(tc.name, func(t *testing.T) {
			out, tr := run(t, tc.name, 7, tc.scale)
			lines := strings.Split(out, "\n")
			if !strings.Contains(lines[tr.FirstCauseLine-1], tc.causeMarker) {
				t.Fatalf("line %d is not a cause record: %q", tr.FirstCauseLine, lines[tr.FirstCauseLine-1])
			}
			if got := strings.Count(out, tc.causeMarker); got != tr.CauseCount {
				t.Errorf("cause records in log = %d, truth = %d", got, tr.CauseCount)
			}
			symptoms := strings.Count(out, tc.symptomMarker)
			if symptoms < 5*tr.CauseCount {
				t.Errorf("symptoms %d not far above causes %d", symptoms, tr.CauseCount)
			}
			for i, l := range lines[:tr.FirstCauseLine-1] {
				if strings.Contains(l, tc.symptomMarker) {
					t.Fatalf("symptom at line %d precedes the first cause", i+1)
				}
			}
			re := regexp.MustCompile("(?i)" + tr.CausePatterns[0])
			if !re.MatchString(tc.goodAnswer) || re.MatchString(tc.symptomAnswer) {
				t.Errorf("pattern %q must match %q and not %q", tr.CausePatterns[0], tc.goodAnswer, tc.symptomAnswer)
			}
		})
	}
}

func TestHealthyTruth(t *testing.T) {
	out, tr := run(t, "healthy", 3, 0.1)
	if tr.Incident || tr.ComponentPattern != "" || tr.CauseCount != 0 || tr.FirstCauseLine != 0 || tr.FirstCauseTime != "" || len(tr.CausePatterns) != 0 {
		t.Errorf("healthy truth has incident fields: %+v", tr)
	}
	if !strings.Contains(out, "retry succeeded") {
		t.Error("healthy log lacks self-healing errors")
	}
}

func TestDeterministicPerSeed(t *testing.T) {
	for name := range scenarios {
		t.Run(name, func(t *testing.T) {
			a, ta := run(t, name, 5, 0.02)
			b, tb := run(t, name, 5, 0.02)
			c, _ := run(t, name, 6, 0.02)
			if a != b || ta.FirstCauseLine != tb.FirstCauseLine || ta.FirstCauseTime != tb.FirstCauseTime {
				t.Error("same seed produced different output")
			}
			if a == c {
				t.Error("different seeds produced the same output")
			}
		})
	}
}

func TestUnknownScenario(t *testing.T) {
	if _, err := generate(&bytes.Buffer{}, "nope", 1, 1); err == nil {
		t.Error("want an error for an unknown scenario")
	}
}
