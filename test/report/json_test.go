package report_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/scoutbin/digest/internal/facts"
	"github.com/scoutbin/digest/internal/record"
	"github.com/scoutbin/digest/internal/report"
)

func TestJSONGroupLocations(t *testing.T) {
	testcases := []struct {
		name    string
		sources []facts.Source
		first   facts.Location
		last    facts.Location
		want    string
	}{
		{
			name:    "single source",
			sources: []facts.Source{{Path: "-"}},
			first:   facts.Location{Source: 0, Line: 2},
			last:    facts.Location{Source: 0, Line: 9},
			want:    `{"first":{"source":"-","line":2},"last":{"source":"-","line":9}}`,
		},
		{
			name:    "several sources",
			sources: []facts.Source{{Path: "a.log"}, {Path: "logs/b.log"}},
			first:   facts.Location{Source: 0, Line: 3},
			last:    facts.Location{Source: 1, Line: 7},
			want:    `{"first":{"source":"a.log","line":3},"last":{"source":"logs/b.log","line":7}}`,
		},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			f := facts.Facts{
				Sources: tc.sources,
				Groups:  []facts.Group{{Level: record.LevelError, First: tc.first, Last: tc.last}},
			}
			var buf bytes.Buffer
			if err := report.JSON(&buf, f, record.LevelNone); err != nil {
				t.Fatal(err)
			}
			var doc struct {
				Groups []map[string]json.RawMessage `json:"groups"`
			}
			if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
				t.Fatal(err)
			}
			got, err := json.Marshal(map[string]json.RawMessage{"first": doc.Groups[0]["first"], "last": doc.Groups[0]["last"]})
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Errorf("locations = %s, want %s", got, tc.want)
			}
		})
	}
}
