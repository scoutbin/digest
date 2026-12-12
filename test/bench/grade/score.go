package main

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"
)

type truth struct {
	Incident         bool     `json:"incident"`
	ComponentPattern string   `json:"component_pattern"`
	CausePatterns    []string `json:"cause_patterns"`
	FirstCauseLine   int      `json:"first_cause_line"`
	FirstCauseTime   string   `json:"first_cause_time"`
	CauseCount       int      `json:"cause_count"`
}

type answer struct {
	Incident       bool   `json:"incident"`
	Component      string `json:"component"`
	RootCause      string `json:"root_cause"`
	FirstCauseLine int    `json:"first_cause_line"`
	FirstCauseTime string `json:"first_cause_time"`
	CauseCount     int    `json:"cause_count"`
	Evidence       string `json:"evidence"`
}

const fieldCount = 6

var timeLayouts = []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05Z07:00", "2006-01-02 15:04:05"}

func parseTime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	for _, layout := range timeLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("unrecognised time %q", s)
}

func readJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

// score returns how many of the six fields are correct and whether the run
// solved the incident. A nil answer scores zero.
func score(t truth, a *answer) (int, bool, error) {
	if a == nil {
		return 0, false, nil
	}
	var ok [fieldCount]bool
	ok[0] = a.Incident == t.Incident
	if !t.Incident {
		for i := 1; i < fieldCount; i++ {
			ok[i] = !a.Incident
		}
		return count(ok), ok[0], nil
	}
	for _, p := range t.CausePatterns {
		re, err := regexp.Compile("(?i)" + p)
		if err != nil {
			return 0, false, err
		}
		if re.MatchString(a.RootCause) {
			ok[1] = true
			break
		}
	}
	component, err := regexp.Compile(`(?i)^(?:` + t.ComponentPattern + `)$`)
	if err != nil {
		return 0, false, err
	}
	ok[2] = component.MatchString(strings.TrimSpace(a.Component))
	ok[3] = a.FirstCauseLine == t.FirstCauseLine
	if want, err := parseTime(t.FirstCauseTime); err != nil {
		return 0, false, err
	} else if got, err := parseTime(a.FirstCauseTime); err == nil {
		ok[4] = got.Unix() == want.Unix()
	}
	ok[5] = a.CauseCount == t.CauseCount
	return count(ok), ok[0] && ok[1] && ok[2], nil
}

func count(ok [fieldCount]bool) int {
	n := 0
	for _, v := range ok {
		if v {
			n++
		}
	}
	return n
}
