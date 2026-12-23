// mixed writes a log that interleaves JSON, logfmt and text lines, with a byte
// order mark, malformed JSON, invalid UTF-8, blank lines, an indented first
// line and collector timestamps before some JSON and logfmt lines. With -truth it also writes the facts digest must report for that log.
// Without flags the log is a fixed script; with -seed it is generated from the
// seed.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math/rand/v2"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	sampleLimit = 200
	bom         = "\xef\xbb\xbf"
	digitSet    = "0123456789"
	hexSet      = "0123456789abcdef"
	alnumSet    = digitSet + "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	stampLayout = "2006-01-02T15:04:05.000Z"
	nanoLayout  = "2006-01-02T15:04:05.000000000Z"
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
// expected sample (the mask). A raw value is a JSON number.
type val struct {
	text, tpl, sample string
	raw               bool
}

type gen func(source) val

func plain(text, tpl string) val { return val{text: text, tpl: tpl, sample: text} }

func masked(text, kind, mask string) val {
	return val{text: text, tpl: "<" + kind + ">", sample: mask}
}

func oneOf(xs ...string) gen {
	return func(s source) val { x := pick(s, xs...); return plain(x, x) }
}

func number(lo, hi int) gen {
	return func(s source) val {
		n := strconv.Itoa(lo + s.IntN(hi-lo+1))
		return val{text: n, tpl: n, sample: n, raw: true}
	}
}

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

func ip(s source) val { return address(s, false) }

func clientIP(s source) val { return address(s, true) }

func address(s source, bracketed bool) val {
	port := strconv.Itoa(1024 + s.IntN(60000))
	var text, mask string
	if s.IntN(2) == 0 {
		first := 1 + s.IntN(223)
		text = fmt.Sprintf("%d.%d.%d.%d", first, s.IntN(256), s.IntN(256), s.IntN(256))
		mask = fmt.Sprintf("%d.*.*.*", first)
		if s.IntN(2) == 0 {
			text, mask = text+":"+port, mask+":"+port
		}
		return val{text: text, tpl: "<ip>", sample: mask}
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
	mask = fmt.Sprintf("%x", h) + strings.Repeat(":*", 7)
	if bracketed && s.IntN(2) == 0 {
		text, mask = "["+text+"]:"+port, "["+mask+"]:"+port
	}
	return val{text: text, tpl: "<ip>", sample: mask}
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

func auth(s source) val {
	scheme := pick(s, "Bearer", "Basic", "bearer")
	return masked(scheme+" "+chars(s, digitSet, 1)+chars(s, hexSet, 15), "auth", scheme+" ***")
}

func jwt(s source) val {
	segment := func(prefix string) string { return prefix + chars(s, alnumSet, 10+s.IntN(20)) }
	return masked(segment("eyJ")+"."+segment("eyJ")+"."+segment(""), "jwt", "eyJ***.***.***")
}

func token(s source) val {
	return masked("sk_live_"+chars(s, alnumSet, 20)+chars(s, digitSet, 1), "token", "<token>")
}

func secret(s source) val {
	return masked(pick(s, "hunter", "correct-horse", "swordfish"), "secret", "<secret>")
}

// lossy holds an invalid UTF-8 run, which digest reads as one U+FFFD.
func lossy(source) val { return val{text: "caf\xe9", tpl: "caf�", sample: "caf�"} }

var slots = map[string]gen{
	"num": num, "id": id, "ip": ip, "str": str, "email": email, "jwt": jwt,
	"token": token, "secret": secret, "lossy": lossy,
}

type kv struct {
	key string
	v   gen
}

type tmpl struct {
	level   string
	msg     string
	fields  []kv
	untimed bool
}

var (
	access = tmpl{level: "info", msg: "request completed", fields: []kv{
		{"method", oneOf("GET", "POST")},
		{"route", oneOf("/api/orders", "/api/users", "/healthz")},
		{"status", number(200, 204)},
		{"duration_ms", number(3, 120)},
		{"client_ip", clientIP},
	}}
	slowRequest = tmpl{level: "warn", msg: "slow request took {num}", fields: []kv{
		{"route", oneOf("/api/orders", "/api/users")},
		{"user_email", email},
		{"api_key", secret},
		{"version", oneOf("1.2.3")},
	}}
	upstreamTimeout = tmpl{level: "error", msg: "upstream timeout calling {ip} after {num}", fields: []kv{
		{"remote_address", clientIP},
		{"authorization", auth},
		{"attempt", number(1, 3)},
	}}
	jwtInvalid = tmpl{level: "error", msg: "token validation failed for {jwt}", fields: []kv{
		{"request_id", id},
	}}
	loginRejected = tmpl{level: "warn", msg: "login rejected for {email} from {ip}"}
	tokenRejected = tmpl{level: "warn", msg: "rejected request with {token} retry after {num}"}
	bindRejected  = tmpl{level: "warn", msg: "directory bind rejected password={secret}"}
	customerLost  = tmpl{level: "warn", msg: "customer {lossy} not found"}
	diskFull      = tmpl{level: "error", msg: "disk full while writing {str}", untimed: true}
	outOfMemory   = tmpl{level: "fatal", msg: "out of memory, shutting down"}
	cacheDebug    = tmpl{level: "debug", msg: "cache refreshed in {num}"}
	heartbeat     = tmpl{msg: "worker heartbeat", fields: []kv{{"pid", number(100, 999)}}}
	attached      = tmpl{level: "warn", msg: "collector attached with stale cache", untimed: true}
	banner        = tmpl{msg: "=== mixed fixture starting ===", untimed: true}
)

var pool = []*tmpl{
	&access, &slowRequest, &upstreamTimeout, &jwtInvalid, &loginRejected, &tokenRejected,
	&bindRejected, &customerLost, &diskFull, &outOfMemory, &cacheDebug, &heartbeat,
}

var (
	levelWords = map[string][]string{
		"fatal": {"fatal", "critical", "panic"}, "error": {"error", "err"}, "warn": {"warn", "warning"},
		"info": {"info", "notice"}, "debug": {"debug"}, "trace": {"trace"},
	}
	pinoLevels = map[string]int{"trace": 10, "debug": 20, "info": 30, "warn": 40, "error": 50, "fatal": 60}
	timeKeys   = []string{"time", "ts", "timestamp", "@timestamp"}
	levelKeys  = []string{"level", "lvl", "severity", "log.level"}
	msgKeys    = []string{"msg", "message"}
	formats    = []string{"json", "logfmt", "text"}
)

// event is one physical line. The format is json, logfmt, text, malformed
// (a JSON line without its closing brace, which digest reads as text) or blank.
type event struct {
	ms     int64
	t      *tmpl
	f      string
	prefix string
}

func series(t *tmpl, n int, start, step int64) []event {
	ev := make([]event, n)
	for i := range ev {
		ev[i] = event{ms: start + int64(i)*step + int64(i)*137%1000, t: t, f: formats[i%len(formats)]}
	}
	return ev
}

func realPlan() []event {
	ev := []event{{t: &attached, f: "text", prefix: bom + "  "}, {t: &banner, f: "text"}}
	for _, p := range []struct {
		t        *tmpl
		n        int
		start, d int64
	}{
		{&access, 120, 123, 5000},
		{&cacheDebug, 30, 3000, 20000},
		{&heartbeat, 9, 15000, 66000},
		{&slowRequest, 9, 40000, 60000},
		{&upstreamTimeout, 30, 7*60000 + 10000, 1500},
		{&jwtInvalid, 3, 150000, 200000},
		{&loginRejected, 4, 33000, 130000},
		{&tokenRejected, 2, 80000, 300000},
		{&bindRejected, 3, 120000, 170000},
		{&customerLost, 3, 95000, 210000},
		{&diskFull, 3, 90000, 200000},
		{&outOfMemory, 1, 9*60000 + 40000, 0},
	} {
		ev = append(ev, series(p.t, p.n, p.start, p.d)...)
	}
	for i := range 3 {
		ev = append(ev, event{ms: 70000 + int64(i)*180000, t: &slowRequest, f: "malformed"})
	}
	for i := range 4 {
		ev = append(ev, event{ms: 100000 + int64(i)*150000, f: "blank"})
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
	ev := []event{{t: &attached, f: "text", prefix: pick(r, "", bom, "  ", bom+"  ")}}
	for range r.IntN(3) {
		ev = append(ev, event{t: &banner, f: "text"})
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
		at := ms + int64(r.IntN(jitter+1))
		ev = append(ev, event{ms: at, t: t, f: pick(r, formats...)})
		switch r.IntN(30) {
		case 0:
			ev = append(ev, event{f: "blank"})
		case 1:
			ev = append(ev, event{ms: at, t: t, f: "malformed"})
		}
	}
	return ev
}

// rec is one record. A nil rec marks a blank line.
type rec struct {
	format      string
	level       string
	ms          int64
	timed       bool
	tpl, sample string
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

// quote wraps a value that never contains quotes, backslashes or control bytes,
// so an invalid UTF-8 byte reaches the log unchanged.
func quote(v string) string { return `"` + v + `"` }

func sampleValue(v string) string {
	if strings.ContainsAny(v, " =\"") {
		return strconv.Quote(v)
	}
	return v
}

// when writes a timestamp as the format reads it and returns the instant it
// denotes: epoch seconds drop the milliseconds.
func when(f string, ms int64, pino bool, s source) (string, int64) {
	at := time.UnixMilli(ms).UTC()
	switch {
	case pino:
		return strconv.FormatInt(ms, 10), ms
	case f == "text":
		return at.Format(pick(s, "2006-01-02 15:04:05,000", stampLayout)), ms
	case f == "logfmt":
		switch s.IntN(3) {
		case 0:
			return strconv.FormatInt(ms/1000, 10), ms - ms%1000
		case 1:
			return strconv.FormatInt(ms, 10), ms
		}
	}
	if s.IntN(2) == 0 {
		return at.Format(stampLayout), ms
	}
	return at.In(time.FixedZone("", 2*3600)).Format("2006-01-02T15:04:05.000-07:00"), ms
}

// collectorPrefix is what a log collector writes before a JSON or logfmt line: the line's
// own instant, with a container-runtime stream tag for some lines and nothing
// for most.
func collectorPrefix(ms int64) string {
	stamp := time.UnixMilli(ms).UTC().Format(nanoLayout) + " "
	switch ms % 10 {
	case 0:
		return stamp
	case 1:
		return stamp + "stdout F "
	case 2:
		return stamp + "stderr F "
	}
	return ""
}

func textLine(t *tmpl, at, word, text string, s source) string {
	switch {
	case t.untimed && t.level == "":
		return text
	case t.untimed && s.IntN(2) == 0:
		return "[" + word + "] " + text
	case t.untimed:
		return strings.ToLower(word) + ": " + text
	case t.level == "":
		return at + " " + text
	}
	switch s.IntN(3) {
	case 0:
		return at + " [" + pick(s, "main", "worker-1") + "] " + word + " " + text
	case 1:
		return at + " [" + word + "] " + text
	}
	return at + " " + word + " " + text
}

// structured writes a JSON or logfmt line and returns the sample suffix for
// its fields.
func structured(f string, t *tmpl, at, word string, pino bool, text string, s source) (string, string) {
	type pair struct {
		key, text string
		raw       bool
	}
	keys := len(timeKeys)
	if f == "logfmt" {
		keys--
	}
	var pairs []pair
	if !t.untimed {
		pairs = append(pairs, pair{pick(s, timeKeys[:keys]...), at, pino})
	}
	if t.level != "" {
		level := pair{pick(s, levelKeys[:keys]...), word, false}
		if pino {
			level.text, level.raw = strconv.Itoa(pinoLevels[t.level]), true
		}
		pairs = append(pairs, level)
	}
	if pino {
		slices.Reverse(pairs)
	}
	pairs = append(pairs, pair{pick(s, msgKeys...), text, false})
	var suffix string
	for _, field := range t.fields {
		v := field.v(s)
		pairs = append(pairs, pair{field.key, v.text, v.raw})
		suffix += " " + field.key + "=" + sampleValue(v.sample)
	}
	parts := make([]string, len(pairs))
	for i, p := range pairs {
		switch {
		case f == "json" && p.raw:
			parts[i] = quote(p.key) + ":" + p.text
		case f == "json":
			parts[i] = quote(p.key) + ":" + quote(p.text)
		case p.text == "" || strings.ContainsAny(p.text, " =\""):
			parts[i] = p.key + "=" + quote(p.text)
		default:
			parts[i] = p.key + "=" + p.text
		}
	}
	if f == "json" {
		return "{" + strings.Join(parts, ",") + "}", suffix
	}
	return strings.Join(parts, " "), suffix
}

func render(e event, s source) (string, *rec) {
	if e.f == "blank" {
		return "", nil
	}
	t, f := e.t, e.f
	if f == "malformed" {
		f = "json"
	}
	text, tpl, sample := message(t, s)
	word := ""
	if t.level != "" {
		word = pick(s, levelWords[t.level]...)
		if s.IntN(2) == 0 {
			word = strings.ToUpper(word)
		}
	}
	pino := f == "json" && s.IntN(3) == 0
	ms, at := epoch+e.ms, ""
	if !t.untimed {
		at, ms = when(f, ms, pino, s)
	}
	var line string
	if f == "text" {
		line = textLine(t, at, word, text, s)
	} else {
		var suffix string
		line, suffix = structured(f, t, at, word, pino, text, s)
		sample += suffix
	}
	if len([]rune(sample)) > sampleLimit {
		log.Fatalf("sample exceeds %d runes: %s", sampleLimit, sample)
	}
	if e.f == "malformed" {
		return strings.TrimSuffix(line, "}"), &rec{format: "text"}
	}
	if f != "text" && !t.untimed {
		line = collectorPrefix(ms) + line
	}
	return e.prefix + line, &rec{f, t.level, ms, !t.untimed, tpl, sample}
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

func facts(recs []*rec) truth {
	t := truth{Sources: []any{}, Groups: []*groupFacts{}, Levels: map[string]int{}}
	for _, l := range []string{"fatal", "error", "warn", "info", "debug", "trace", "none"} {
		t.Levels[l] = 0
	}
	t.Input.Lines = len(recs)
	groups := map[string]*groupFacts{}
	var lo, hi int64
	timed := 0
	for i, r := range recs {
		if r == nil {
			continue
		}
		t.Input.Records++
		switch r.format {
		case "json":
			t.Input.Formats.JSON++
		case "logfmt":
			t.Input.Formats.Logfmt++
		default:
			t.Input.Formats.Text++
		}
		level := r.level
		if level == "" {
			level = "none"
			if r.format == "text" && !r.timed {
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
	recs := make([]*rec, len(events))
	for i, e := range events {
		var line string
		line, recs[i] = render(e, s)
		fmt.Fprintln(w, line)
	}
	if err := w.Flush(); err != nil {
		log.Fatal(err)
	}

	if *truthPath != "" {
		b, err := json.Marshal(facts(recs))
		if err == nil {
			err = os.WriteFile(*truthPath, append(b, '\n'), 0o644)
		}
		if err != nil {
			log.Fatal(err)
		}
	}
}
