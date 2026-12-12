// grade scores benchmark runs against their ground truth, checks the run
// transcripts for rule breaches, and prints a Markdown report.
package main

import (
	"encoding/csv"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
)

type run struct {
	id, scenario, model, arm string
	tokens, toolUses, durMS  float64
	fields                   int
	solved                   bool
	flags                    []string
}

func main() {
	runsPath := flag.String("runs", "", "runs CSV")
	flag.Parse()
	runs, err := loadRuns(*runsPath)
	if err != nil {
		log.Fatal(err)
	}
	report(os.Stdout, runs)
}

func loadRuns(path string) ([]run, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("%s is empty", path)
	}
	col := map[string]int{}
	for i, h := range rows[0] {
		col[strings.TrimSpace(h)] = i
	}
	for _, h := range []string{"run_id", "scenario", "model", "arm", "tokens", "tool_uses", "duration_ms", "truth", "answer", "transcript"} {
		if _, ok := col[h]; !ok {
			return nil, fmt.Errorf("missing column %q", h)
		}
	}
	var runs []run
	for _, row := range rows[1:] {
		get := func(h string) string { return strings.TrimSpace(row[col[h]]) }
		r := run{id: get("run_id"), scenario: get("scenario"), model: get("model"), arm: get("arm")}
		for h, dst := range map[string]*float64{"tokens": &r.tokens, "tool_uses": &r.toolUses, "duration_ms": &r.durMS} {
			if *dst, err = strconv.ParseFloat(get(h), 64); err != nil {
				return nil, fmt.Errorf("run %s: %s: %w", r.id, h, err)
			}
		}
		var t truth
		if err := readJSON(get("truth"), &t); err != nil {
			return nil, fmt.Errorf("run %s: truth: %w", r.id, err)
		}
		var a *answer
		var parsed answer
		if readJSON(get("answer"), &parsed) == nil {
			a = &parsed
		}
		if r.fields, r.solved, err = score(t, a); err != nil {
			return nil, fmt.Errorf("run %s: %w", r.id, err)
		}
		r.flags = inspectTranscript(get("transcript"), r.arm, get("truth"))
		runs = append(runs, r)
	}
	return runs, nil
}

func inspectTranscript(path, arm, truthPath string) []string {
	f, err := os.Open(path)
	if err != nil {
		return []string{"transcript unreadable"}
	}
	defer f.Close()
	flags, err := violations(f, arm, truthPath)
	if err != nil {
		return append(flags, "transcript unreadable")
	}
	return flags
}

func report(out io.Writer, all []run) {
	var runs, excluded []run
	for _, r := range all {
		if len(r.flags) > 0 {
			excluded = append(excluded, r)
		} else {
			runs = append(runs, r)
		}
	}
	p := func(format string, args ...any) { fmt.Fprintf(out, format+"\n", args...) }

	p("## Runs\n")
	p("| run | scenario | model | arm | solved | fields | tokens | tool uses | duration s |")
	p("|---|---|---|---|---|---|---|---|---|")
	for _, r := range runs {
		p("| %s | %s | %s | %s | %v | %d/%d | %.0f | %.0f | %.1f |", r.id, r.scenario, r.model, r.arm, r.solved, r.fields, fieldCount, r.tokens, r.toolUses, r.durMS/1000)
	}

	if len(excluded) > 0 {
		p("\n## Excluded runs\n")
		for _, r := range excluded {
			p("- %s (%s, %s, %s): %s", r.id, r.scenario, r.model, r.arm, strings.Join(r.flags, "; "))
		}
	}

	p("\n## Aggregate\n")
	p("| model | arm | runs | solved | mean fields | median tokens | mean tokens | median tool uses | median duration s |")
	p("|---|---|---|---|---|---|---|---|---|")
	groups := map[[2]string][]run{}
	var keys [][2]string
	for _, r := range runs {
		k := [2]string{r.model, r.arm}
		if groups[k] == nil {
			keys = append(keys, k)
		}
		groups[k] = append(groups[k], r)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i][0] != keys[j][0] {
			return keys[i][0] < keys[j][0]
		}
		return keys[i][1] < keys[j][1]
	})
	for _, k := range keys {
		rs := groups[k]
		var solved, fields, tokens, tools, durs []float64
		for _, r := range rs {
			solved = append(solved, b2f(r.solved))
			fields = append(fields, float64(r.fields))
			tokens = append(tokens, r.tokens)
			tools = append(tools, r.toolUses)
			durs = append(durs, r.durMS/1000)
		}
		p("| %s | %s | %d | %.0f%% | %.2f | %.0f | %.0f | %.1f | %.1f |", k[0], k[1], len(rs), 100*mean(solved), mean(fields), median(tokens), mean(tokens), median(tools), median(durs))
	}

	pairs := pair(runs)
	p("\n## Paired comparison (with vs without)\n")
	p("| scenario | model | token ratio | fewer tokens | solved |")
	p("|---|---|---|---|---|")
	for _, pr := range pairs {
		p("| %s | %s | %.2f | %s | %s |", pr.with.scenario, pr.with.model, pr.with.tokens/pr.without.tokens, pr.fewer(), pr.outcome())
	}

	p("\n## Tests\n")
	p("| scope | pairs | with fewer tokens | token sign test p | solved with only | solved without only | solved McNemar p |")
	p("|---|---|---|---|---|---|---|")
	models := map[string]bool{}
	for _, pr := range pairs {
		models[pr.with.model] = true
	}
	scopes := []string{""}
	for m := range models {
		scopes = append(scopes, m)
	}
	sort.Strings(scopes[1:])
	for _, m := range scopes {
		var n, fewer, nonTies, withOnly, withoutOnly int
		for _, pr := range pairs {
			if m != "" && pr.with.model != m {
				continue
			}
			n++
			switch pr.fewer() {
			case "with":
				fewer++
				nonTies++
			case "without":
				nonTies++
			}
			switch pr.outcome() {
			case "with only":
				withOnly++
			case "without only":
				withoutOnly++
			}
		}
		name := m
		if m == "" {
			name = "overall"
		}
		p("| %s | %d | %d/%d | %.4f | %d | %d | %.4f |", name, n, fewer, nonTies, signTest(fewer, nonTies), withOnly, withoutOnly, signTest(withOnly, withOnly+withoutOnly))
	}
}

type pairing struct{ with, without run }

func (p pairing) fewer() string {
	switch {
	case p.with.tokens < p.without.tokens:
		return "with"
	case p.with.tokens > p.without.tokens:
		return "without"
	}
	return "tie"
}

func (p pairing) outcome() string {
	switch {
	case p.with.solved && p.without.solved:
		return "both"
	case p.with.solved:
		return "with only"
	case p.without.solved:
		return "without only"
	}
	return "neither"
}

// pair matches the k-th run of each arm within a scenario and model.
func pair(runs []run) []pairing {
	type key struct{ scenario, model string }
	arms := map[key]map[string][]run{}
	var keys []key
	for _, r := range runs {
		k := key{r.scenario, r.model}
		if arms[k] == nil {
			arms[k] = map[string][]run{}
			keys = append(keys, k)
		}
		arms[k][r.arm] = append(arms[k][r.arm], r)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].scenario != keys[j].scenario {
			return keys[i].scenario < keys[j].scenario
		}
		return keys[i].model < keys[j].model
	})
	var out []pairing
	for _, k := range keys {
		with, without := arms[k]["with"], arms[k]["without"]
		for i := range min(len(with), len(without)) {
			if without[i].tokens > 0 && !math.IsNaN(with[i].tokens) {
				out = append(out, pairing{with[i], without[i]})
			}
		}
	}
	return out
}

func b2f(b bool) float64 {
	if b {
		return 1
	}
	return 0
}
