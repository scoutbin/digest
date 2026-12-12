// gen writes an incident log and the ground truth for one benchmark
// scenario. The same scenario and seed always produce the same bytes.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	hexSet   = "0123456789abcdef"
	isoStamp = "2006-01-02T15:04:05.000Z"
)

type truth struct {
	Scenario         string   `json:"scenario"`
	Seed             int64    `json:"seed"`
	Incident         bool     `json:"incident"`
	ComponentPattern string   `json:"component_pattern"`
	CausePatterns    []string `json:"cause_patterns"`
	FirstCauseLine   int      `json:"first_cause_line"`
	FirstCauseTime   string   `json:"first_cause_time"`
	CauseCount       int      `json:"cause_count"`
}

type scenario struct {
	incident  bool
	component string
	pattern   string
	build     func(b *builder)
}

var scenarios = map[string]scenario{
	"db-pool":    {true, `orders(-api|-service)?|order-?service`, dbPoolPattern, dbPool},
	"disk-full":  {true, `ingest(-worker)?(\.spool)?`, diskPattern, diskFull},
	"loud-decoy": {true, "scheduler", decoyPattern, loudDecoy},
	"healthy":    {build: healthy},
}

// rec is one log record, possibly several lines, at one instant.
type rec struct {
	t     time.Time
	text  string
	cause bool
}

type tmpl func(t time.Time) string

type weighted struct {
	w int
	f tmpl
}

func w(n int, f tmpl) weighted { return weighted{n, f} }

type builder struct {
	r     *rand.Rand
	scale float64
	start time.Time
	recs  []rec
}

func (b *builder) add(t time.Time, text string)      { b.recs = append(b.recs, rec{t: t, text: text}) }
func (b *builder) addCause(t time.Time, text string) { b.recs = append(b.recs, rec{t, text, true}) }

func (b *builder) n(count int) int { return max(1, int(float64(count)*b.scale)) }

func (b *builder) intn(lo, hi int) int { return lo + b.r.IntN(hi-lo+1) }

func (b *builder) pick(xs ...string) string { return xs[b.r.IntN(len(xs))] }

func (b *builder) hex(n int) string {
	s := make([]byte, n)
	for i := range s {
		s[i] = hexSet[b.r.IntN(len(hexSet))]
	}
	return string(s)
}

func (b *builder) at(span time.Duration, lo, hi float64) time.Time {
	return b.start.Add(time.Duration(float64(span) * (lo + (hi-lo)*b.r.Float64())))
}

func (b *builder) between(from, to time.Time) time.Time {
	return from.Add(time.Duration(b.r.Int64N(int64(to.Sub(from)))))
}

// scatter places count records at uniform random instants in [from, to), each
// drawn from the weighted templates.
func (b *builder) scatter(from, to time.Time, count int, ws ...weighted) {
	total := 0
	for _, x := range ws {
		total += x.w
	}
	for range b.n(count) {
		t := b.between(from, to)
		pickAt := b.r.IntN(total)
		for _, x := range ws {
			if pickAt < x.w {
				b.add(t, x.f(t))
				break
			}
			pickAt -= x.w
		}
	}
}

// causeTimes returns count instants from first on, spaced by about gap.
func (b *builder) causeTimes(first time.Time, count int, gap time.Duration) []time.Time {
	ts := make([]time.Time, count)
	t := first
	for i := range ts {
		ts[i] = t
		t = t.Add(gap/2 + time.Duration(b.r.Int64N(int64(gap))))
	}
	return ts
}

func stamp(t time.Time) string { return t.UTC().Format(isoStamp) }

func encode(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return strings.TrimSuffix(buf.String(), "\n")
}

// object renders an ordered JSON object from key, value pairs.
func object(kv ...any) string {
	var sb strings.Builder
	sb.WriteByte('{')
	for i := 0; i < len(kv); i += 2 {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteString(encode(kv[i]) + ":" + encode(kv[i+1]))
	}
	sb.WriteByte('}')
	return sb.String()
}

func logfmt(t time.Time, level, msg string, kv ...string) string {
	var sb strings.Builder
	sb.WriteString("time=" + stamp(t) + " level=" + level + " msg=" + strconv.Quote(msg))
	for i := 0; i < len(kv); i += 2 {
		v := kv[i+1]
		if v == "" || strings.ContainsAny(v, " \"=") {
			v = strconv.Quote(v)
		}
		sb.WriteString(" " + kv[i] + "=" + v)
	}
	return sb.String()
}

func generate(out io.Writer, name string, seed int64, scale float64) (truth, error) {
	sc, ok := scenarios[name]
	if !ok {
		return truth{}, fmt.Errorf("unknown scenario %q", name)
	}
	r := rand.New(rand.NewPCG(uint64(seed), 0x9e3779b97f4a7c15))
	start := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(r.IntN(20*24*60)) * time.Minute)
	b := &builder{r: r, scale: scale, start: start}
	sc.build(b)
	sort.SliceStable(b.recs, func(i, j int) bool { return b.recs[i].t.Before(b.recs[j].t) })

	tr := truth{Scenario: name, Seed: seed, Incident: sc.incident, ComponentPattern: sc.component, CausePatterns: []string{}}
	if sc.incident {
		tr.CausePatterns = []string{sc.pattern}
	}
	bw := bufio.NewWriter(out)
	line := 1
	for _, x := range b.recs {
		if x.cause {
			if tr.CauseCount == 0 {
				tr.FirstCauseLine = line
				tr.FirstCauseTime = x.t.UTC().Format(time.RFC3339)
			}
			tr.CauseCount++
		}
		bw.WriteString(x.text)
		bw.WriteByte('\n')
		line += strings.Count(x.text, "\n") + 1
	}
	return tr, bw.Flush()
}

func main() {
	name := flag.String("scenario", "", "scenario name")
	seed := flag.Int64("seed", 1, "seed")
	logPath := flag.String("log", "", "log output path")
	truthPath := flag.String("truth", "", "truth output path")
	flag.Parse()
	if *logPath == "" || *truthPath == "" {
		log.Fatal("-log and -truth are required")
	}
	f, err := os.Create(*logPath)
	if err != nil {
		log.Fatal(err)
	}
	tr, err := generate(f, *name, *seed, 1)
	if err != nil {
		log.Fatal(err)
	}
	if err := f.Close(); err != nil {
		log.Fatal(err)
	}
	data, err := json.MarshalIndent(tr, "", "  ")
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(*truthPath, append(data, '\n'), 0o644); err != nil {
		log.Fatal(err)
	}
}
