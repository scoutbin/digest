// legacy-text writes a log4j-style text log with CRLF line endings to stdout.
// With -truth it also writes the facts digest must report for that log. Without
// flags the log is a fixed script; with -seed it is generated from the seed.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math/rand/v2"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	sampleLimit = 200
	digitSet    = "0123456789"
	hexSet      = "0123456789abcdef"
	alnumSet    = digitSet + "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	stampLayout = "2006-01-02T15:04:05.000Z"
)

var epoch = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC).UnixMilli()

type source interface{ IntN(n int) int }

// fixedSource is the source of real mode: an LCG with a fixed start, so the
// sequence does not depend on the Go version.
type fixedSource uint64

func (f *fixedSource) IntN(n int) int {
	*f = *f*6364136223846793005 + 1442695040888963407
	return int(uint64(*f)>>33) % n
}

// val is one filled slot: how it is written in the log, and how it appears in
// the expected template (a kind placeholder for sensitive slots) and in the
// expected sample (the mask).
type val struct{ text, tpl, sample string }

type gen func(source) val

func plain(text, tpl string) val { return val{text, tpl, text} }

func masked(text, kind, mask string) val { return val{text, "<" + kind + ">", mask} }

func pick(s source, xs ...string) string { return xs[s.IntN(len(xs))] }

func chars(s source, set string, n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = set[s.IntN(len(set))]
	}
	return string(b)
}

func num(s source) val {
	t := strconv.Itoa(1 + s.IntN(9999))
	if s.IntN(3) == 0 {
		t += "." + chars(s, digitSet, 1)
	}
	return plain(t+pick(s, "", "ms", "s", "KB", "%"), "<num>")
}

func id(s source) val {
	return plain("req_"+chars(s, digitSet, 1)+chars(s, hexSet, 7), "<id>")
}

func str(s source) val {
	return plain("'"+pick(s, "orders", "user lookup", "cache refresh")+"'", "<str>")
}

func ip(s source) val {
	port := strconv.Itoa(1024 + s.IntN(60000))
	var text, mask string
	if s.IntN(2) == 0 {
		first := 1 + s.IntN(223)
		text = fmt.Sprintf("%d.%d.%d.%d", first, s.IntN(256), s.IntN(256), s.IntN(256))
		mask = fmt.Sprintf("%d.*.*.*", first)
		if s.IntN(2) == 0 {
			text, mask = text+":"+port, mask+":"+port
		}
		return val{text, "<ip>", mask}
	}
	h := 1 + s.IntN(0xffff>>(4*s.IntN(4)))
	text = fmt.Sprintf("%x", h)
	if s.IntN(2) == 0 {
		text = fmt.Sprintf("%04X", h)
	}
	if s.IntN(2) == 0 {
		text += fmt.Sprintf("::%x", 1+s.IntN(0xffff))
	} else {
		for range 7 {
			text += fmt.Sprintf(":%x", s.IntN(0x10000))
		}
	}
	return val{text, "<ip>", fmt.Sprintf("%x", h) + strings.Repeat(":*", 7)}
}

func email(s source) val {
	tld := pick(s, "com", "org", "io", "nl")
	shown := tld
	if s.IntN(2) == 0 {
		shown = strings.ToUpper(tld)
	}
	local, domain := pick(s, "jane.doe", "j_smith", "admin"), pick(s, "example", "mail.example")
	return masked(local+"@"+domain+"."+shown, "email", "***@***."+tld)
}

func userinfo(s source) val {
	scheme := pick(s, "https", "http", "ssh")
	hosts := []struct{ text, tpl string }{{"git.example.com", "git.example.com"}, {"hooks.example.org:8443", "hooks.example.org:<num>"}}
	host := hosts[s.IntN(len(hosts))]
	path := pick(s, "/repo.git", "/hook")
	user, mask := pick(s, "ci", "deploy"), "***"
	if s.IntN(2) == 0 {
		user += ":" + pick(s, "s3cr3t", "hunter2")
		mask += ":***"
	}
	return val{scheme + "://" + user + "@" + host.text + path, scheme + "://<userinfo>@" + host.tpl + path, scheme + "://" + mask + "@" + host.text + path}
}

func token(s source) val {
	return masked("sk_live_"+chars(s, alnumSet, 20)+chars(s, digitSet, 1), "token", "<token>")
}

func secret(s source) val {
	return masked(pick(s, "hunter", "correct-horse", "swordfish"), "secret", "<secret>")
}

var slots = map[string]gen{
	"num": num, "id": id, "ip": ip, "str": str,
	"email": email, "userinfo": userinfo, "token": token, "secret": secret,
}

// tmpl is one kind of record. A header is an unindented exception line and a
// trace holds indented lines; both are continuations of the record.
type tmpl struct {
	level   string
	msg     string
	header  string
	trace   []string
	untimed bool
}

var (
	accepted       = tmpl{level: "info", msg: "connection accepted from {ip}"}
	cacheRefreshed = tmpl{level: "debug", msg: "cache refreshed in {num}"}
	spanStarted    = tmpl{level: "trace", msg: "span started {id}"}
	heartbeat      = tmpl{msg: "worker heartbeat pid {num}"}
	retry          = tmpl{level: "warn", msg: "retry {num} after timeout on {str}"}
	slowQuery      = tmpl{level: "warn", msg: "slow query on {str} took {num}"}
	loginRejected  = tmpl{level: "warn", msg: "login rejected for {email} from {ip}"}
	keyDeprecated  = tmpl{level: "warn", msg: "api key {token} is deprecated"}
	bindRejected   = tmpl{level: "warn", msg: "directory bind rejected password={secret}"}
	dbFailed       = tmpl{
		level:  "error",
		msg:    "database connection failed after {num}",
		header: "java.sql.SQLTransientConnectionException: pool exhausted",
		trace: []string{
			"\tat com.orderdesk.db.Pool.acquire(Pool.java:112)",
			"\tat com.orderdesk.orders.Repo.load(Repo.java:48)",
			"    ... 18 more",
		},
	}
	cloneFailed = tmpl{level: "error", msg: "clone failed for {userinfo}"}
	diskFull    = tmpl{level: "error", msg: "disk full while writing {str}", untimed: true}
	outOfMemory = tmpl{
		level:  "fatal",
		msg:    "out of memory, shutting down",
		header: "java.lang.OutOfMemoryError: Java heap space",
		trace:  []string{"\tat com.orderdesk.cache.Store.grow(Store.java:301)"},
	}
	bannerStart  = tmpl{msg: "=== orderdesk 4.2.1 starting ===", untimed: true}
	bannerConfig = tmpl{msg: "Loading configuration from /etc/orderdesk/app.conf", untimed: true}
	bannerStop   = tmpl{msg: "=== orderdesk stopped ===", untimed: true}
)

var pool = []*tmpl{
	&accepted, &cacheRefreshed, &spanStarted, &heartbeat, &retry, &slowQuery, &loginRejected,
	&keyDeprecated, &bindRejected, &dbFailed, &cloneFailed, &diskFull, &outOfMemory,
}

var levelWords = map[string][]string{
	"fatal": {"FATAL", "CRITICAL"}, "error": {"ERROR", "ERR"}, "warn": {"WARN", "WARNING"},
	"info": {"INFO"}, "debug": {"DEBUG"}, "trace": {"TRACE"},
}

type event struct {
	ms int64
	t  *tmpl
}

func series(t *tmpl, n int, start, step int64) []event {
	ev := make([]event, n)
	for i := range ev {
		ev[i] = event{start + int64(i)*step + int64(i)*137%1000, t}
	}
	return ev
}

func realPlan() []event {
	ev := []event{{0, &bannerStart}, {0, &bannerConfig}}
	for _, p := range []struct {
		t        *tmpl
		n        int
		start, d int64
	}{
		{&accepted, 120, 123, 5000},
		{&cacheRefreshed, 30, 3000, 20000},
		{&spanStarted, 40, 1500, 15000},
		{&heartbeat, 10, 15000, 60000},
		{&retry, 12, 20000, 47000},
		{&slowQuery, 6, 61000, 90000},
		{&loginRejected, 5, 33000, 101000},
		{&keyDeprecated, 2, 70000, 330000},
		{&bindRejected, 3, 120000, 150000},
		{&dbFailed, 25, 7*60000 + 10000, 1500},
		{&cloneFailed, 2, 200000, 300000},
		{&diskFull, 3, 90000, 200000},
		{&outOfMemory, 1, 9*60000 + 40000, 0},
		{&bannerStop, 1, 10 * 60000, 0},
	} {
		ev = append(ev, series(p.t, p.n, p.start, p.d)...)
	}
	sort.SliceStable(ev, func(i, j int) bool { return ev[i].ms < ev[j].ms })
	return ev
}

func randomPlan(r *rand.Rand) []event {
	chosen := []*tmpl{pool[0]}
	perm := r.Perm(len(pool) - 1)
	for _, i := range perm[:1+r.IntN(len(pool)-1)] {
		chosen = append(chosen, pool[1+i])
	}
	n := 200 + r.IntN(1800)
	jitter := r.IntN(3000)
	burst := chosen[1+r.IntN(len(chosen)-1)]
	burstStart, burstLen := r.IntN(n), 10+r.IntN(40)
	var ev []event
	for range r.IntN(3) {
		ev = append(ev, event{0, []*tmpl{&bannerStart, &bannerConfig}[r.IntN(2)]})
	}
	var ms int64
	for i := range n {
		t := chosen[0]
		if i >= burstStart && i < burstStart+burstLen {
			t = burst
			ms += int64(1 + r.IntN(20))
		} else {
			ms += int64(1 + r.IntN(2000))
			if r.IntN(10) >= 7 {
				t = chosen[1+r.IntN(len(chosen)-1)]
			}
		}
		ev = append(ev, event{ms + int64(r.IntN(jitter+1)), t})
	}
	return ev
}

type rec struct {
	level       string
	ms          int64
	timed       bool
	tpl, sample string
}

// out is one physical line. A nil rec marks a continuation line.
type out struct {
	text string
	rec  *rec
}

func message(t *tmpl, s source) (text, tpl, sample string) {
	var texts, tpls, samples []string
	for _, tok := range strings.Fields(t.msg) {
		v := plain(tok, tok)
		if head, slot, ok := strings.Cut(tok, "{"); ok {
			v = slots[strings.TrimSuffix(slot, "}")](s)
			v.text, v.tpl, v.sample = head+v.text, head+v.tpl, head+v.sample
		}
		texts, tpls, samples = append(texts, v.text), append(tpls, v.tpl), append(samples, v.sample)
	}
	return strings.Join(texts, " "), strings.Join(tpls, " "), strings.Join(samples, " ")
}

func stampText(at time.Time, s source) string {
	switch s.IntN(5) {
	case 0, 1:
		return at.Format("2006-01-02 15:04:05,000")
	case 2:
		return at.Format("2006/01/02 15:04:05.000")
	case 3:
		return at.Format(stampLayout)
	}
	return at.In(time.FixedZone("", 2*3600)).Format("2006-01-02T15:04:05.000-07:00")
}

func line(t *tmpl, ms int64, text string, s source) string {
	word := ""
	if t.level != "" {
		word = pick(s, levelWords[t.level]...)
	}
	switch {
	case t.untimed && t.level == "":
		return text
	case t.untimed && s.IntN(2) == 0:
		return "[" + word + "] " + text
	case t.untimed:
		return strings.ToLower(word) + ": " + text
	}
	at := stampText(time.UnixMilli(ms).UTC(), s)
	if t.level == "" {
		return at + " " + text
	}
	switch s.IntN(4) {
	case 0:
		return at + " [" + pick(s, "main", "worker-1", "scheduler") + "] " + word + " " + text
	case 1:
		return at + " " + word + " - " + text
	case 2:
		return fmt.Sprintf("[%d-%d] ", 1000+ms/1000%9000, ms%16) + at + " [" + word + "] " + text
	}
	return at + " " + word + ": " + text
}

func render(t *tmpl, ms int64, s source) []out {
	text, tpl, sample := message(t, s)
	if len([]rune(sample)) > sampleLimit {
		log.Fatalf("sample exceeds %d runes: %s", sampleLimit, sample)
	}
	outs := []out{{line(t, ms, text, s), &rec{t.level, ms, !t.untimed, tpl, sample}}}
	if t.header != "" {
		outs = append(outs, out{t.header, nil})
	}
	for _, l := range t.trace {
		outs = append(outs, out{l, nil})
	}
	return outs
}

type loc struct {
	Source string `json:"source"`
	Line   int    `json:"line"`
}

type groupFacts struct {
	Level    string  `json:"level"`
	Template string  `json:"template"`
	Count    int     `json:"count"`
	Sample   string  `json:"sample"`
	First    loc     `json:"first"`
	Last     loc     `json:"last"`
	Earliest *string `json:"earliest"`
	Latest   *string `json:"latest"`
}

type timeFacts struct {
	Earliest    string   `json:"earliest"`
	Latest      string   `json:"latest"`
	SpanSeconds float64  `json:"span_seconds"`
	PerMinute   *float64 `json:"per_minute"`
	Untimed     int      `json:"untimed"`
}

type truth struct {
	Input struct {
		Lines         int  `json:"lines"`
		Records       int  `json:"records"`
		Continuations int  `json:"continuations"`
		Unrecognized  int  `json:"unrecognized"`
		Truncated     int  `json:"truncated"`
		Binary        bool `json:"binary"`
		Formats       struct {
			JSON   int `json:"json"`
			Logfmt int `json:"logfmt"`
			Text   int `json:"text"`
		} `json:"formats"`
	} `json:"input"`
	Sources      []any          `json:"sources"`
	Levels       map[string]int `json:"levels"`
	Time         *timeFacts     `json:"time"`
	Groups       []*groupFacts  `json:"groups"`
	GroupsCapped bool           `json:"groups_capped"`
	Ungrouped    int            `json:"ungrouped"`
}

func stamp(ms int64) string { return time.UnixMilli(ms).UTC().Format(stampLayout) }

func facts(outs []out) truth {
	t := truth{Sources: []any{}, Groups: []*groupFacts{}, Levels: map[string]int{}}
	for _, l := range []string{"fatal", "error", "warn", "info", "debug", "trace", "none"} {
		t.Levels[l] = 0
	}
	t.Input.Lines = len(outs)
	groups := map[string]*groupFacts{}
	var lo, hi int64
	timed := 0
	for i, o := range outs {
		r := o.rec
		if r == nil {
			t.Input.Continuations++
			continue
		}
		t.Input.Records++
		t.Input.Formats.Text++
		level := r.level
		if level == "" {
			level = "none"
			if !r.timed {
				t.Input.Unrecognized++
			}
		}
		t.Levels[level]++
		if r.timed {
			if timed == 0 || r.ms < lo {
				lo = r.ms
			}
			if timed == 0 || r.ms > hi {
				hi = r.ms
			}
			timed++
		}
		if level != "warn" && level != "error" && level != "fatal" {
			continue
		}
		key := level + "\x00" + r.tpl
		g := groups[key]
		if g == nil {
			g = &groupFacts{Level: level, Template: r.tpl, Sample: r.sample, First: loc{"-", i + 1}}
			groups[key] = g
			t.Groups = append(t.Groups, g)
		}
		g.Count++
		g.Last = loc{"-", i + 1}
		if r.timed {
			at := stamp(r.ms)
			if g.Earliest == nil || at < *g.Earliest {
				g.Earliest = &at
			}
			if g.Latest == nil || at > *g.Latest {
				g.Latest = &at
			}
		}
	}
	sort.SliceStable(t.Groups, func(i, j int) bool {
		a, b := t.Groups[i], t.Groups[j]
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		return a.First.Line < b.First.Line
	})
	if timed > 0 {
		span := hi - lo
		t.Time = &timeFacts{Earliest: stamp(lo), Latest: stamp(hi), SpanSeconds: float64(span) / 1000, Untimed: t.Input.Records - timed}
		if span > 0 {
			perMinute := float64((int64(timed)*1200000+span)/(2*span)) / 10
			t.Time.PerMinute = &perMinute
		}
	}
	return t
}

func main() {
	var seed uint64
	random := false
	flag.Func("seed", "generate from this seed instead of the fixed script", func(v string) (err error) {
		seed, err = strconv.ParseUint(v, 10, 64)
		random = err == nil
		return err
	})
	truthPath := flag.String("truth", "", "write the expected facts to this file")
	flag.Parse()

	var s source = new(fixedSource)
	events := realPlan()
	if random {
		r := rand.New(rand.NewPCG(seed, 0))
		s, events = r, randomPlan(r)
	}

	w := bufio.NewWriter(os.Stdout)
	var outs []out
	for _, e := range events {
		for _, o := range render(e.t, epoch+e.ms, s) {
			outs = append(outs, o)
			fmt.Fprint(w, o.text, "\r\n")
		}
	}
	if err := w.Flush(); err != nil {
		log.Fatal(err)
	}

	if *truthPath != "" {
		b, err := json.Marshal(facts(outs))
		if err == nil {
			err = os.WriteFile(*truthPath, append(b, '\n'), 0o644)
		}
		if err != nil {
			log.Fatal(err)
		}
	}
}
