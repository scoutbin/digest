// worker-logfmt writes a logfmt job-processing log to stdout. With -truth it
// also writes the facts digest must report for that log. Without flags the log
// is a fixed script; with -seed it is generated from the seed.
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
	upperSet    = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	lowerSet    = "abcdefghijklmnopqrstuvwxyz"
	alnumSet    = digitSet + upperSet + lowerSet
	stampLayout = "2006-01-02T15:04:05.000Z"
	microLayout = "2006-01-02T15:04:05.000000Z"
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
// the expected template and in the expected sample.
type val struct{ text, tpl, sample string }

type gen func(source) val

func plain(text, tpl string) val { return val{text, tpl, text} }

func masked(text, kind, mask string) val { return val{text, "<" + kind + ">", mask} }

func oneOf(xs ...string) gen {
	return func(s source) val { x := pick(s, xs...); return plain(x, x) }
}

func number(lo, hi int) gen {
	return func(s source) val {
		n := strconv.Itoa(lo + s.IntN(hi-lo+1))
		return plain(n, n)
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

func group(s, sep string) string {
	var parts []string
	for len(s) > 4 {
		parts = append(parts, s[:4])
		s = s[4:]
	}
	return strings.Join(append(parts, s), sep)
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
	mask = fmt.Sprintf("%x", h) + strings.Repeat(":*", 7)
	if bracketed && s.IntN(2) == 0 {
		text, mask = "["+text+"]:"+port, "["+mask+"]:"+port
	}
	return val{text, "<ip>", mask}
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

func phone(s source) val {
	cc := pick(s, "1", "31", "44", "49", "351")
	sub := chars(s, digitSet, 8+s.IntN(2))
	sep := pick(s, " ", "-", ".", "")
	return masked("+"+cc+sep+sub[:2]+sep+sub[2:5]+sep+sub[5:], "phone", "+"+cc+"***")
}

var ibanCountries = []struct {
	code            string
	letters, digits int
}{{"NL", 4, 10}, {"GB", 4, 14}, {"DE", 0, 18}, {"BE", 0, 12}}

func iban(s source) val {
	c := ibanCountries[s.IntN(len(ibanCountries))]
	bban := chars(s, upperSet, c.letters) + chars(s, digitSet, c.digits)
	text := c.code + ibanCheck(c.code, bban) + bban
	sep := pick(s, "", " ")
	return masked(group(text, sep), "iban", group(c.code+strings.Repeat("*", len(text)-2), sep))
}

func ibanCheck(code, bban string) string {
	rem := 0
	for _, c := range bban + code + "00" {
		if c >= 'A' {
			rem = (rem*100 + int(c-'A') + 10) % 97
		} else {
			rem = (rem*10 + int(c-'0')) % 97
		}
	}
	return fmt.Sprintf("%02d", 98-rem)
}

func card(s source) val {
	n := []int{13, 15, 16, 19}[s.IntN(4)]
	payload := strconv.Itoa(2+s.IntN(5)) + chars(s, digitSet, n-2)
	sep := pick(s, "", " ", "-")
	return masked(group(payload+luhnCheck(payload), sep), "card", group(strings.Repeat("*", n), sep))
}

func luhnCheck(payload string) string {
	sum := 0
	for i := range payload {
		d := int(payload[len(payload)-1-i] - '0')
		if i%2 == 0 {
			if d *= 2; d > 9 {
				d -= 9
			}
		}
		sum += d
	}
	return strconv.Itoa((10 - sum%10) % 10)
}

func auth(s source) val {
	scheme := pick(s, "Bearer", "Basic", "bearer")
	return masked(scheme+" "+chars(s, digitSet, 1)+chars(s, hexSet, 15), "auth", scheme+" ***")
}

func jwt(s source) val {
	segment := func(prefix string) string { return prefix + chars(s, alnumSet, 10+s.IntN(20)) }
	return masked(segment("eyJ")+"."+segment("eyJ")+"."+segment(""), "jwt", "eyJ***.***.***")
}

func userinfo(s source) val {
	const rest, tplRest = "@hooks.example.org:8443/repo.git", "@hooks.example.org:<num>/repo.git"
	user, mask := pick(s, "ci", "deploy"), "***"
	if s.IntN(2) == 0 {
		user += ":" + pick(s, "s3cr3t", "hunter2")
		mask += ":***"
	}
	return val{"https://" + user + rest, "https://<userinfo>" + tplRest, "https://" + mask + rest}
}

func token(s source) val {
	return masked("sk_live_"+chars(s, alnumSet, 20)+chars(s, digitSet, 1), "token", "<token>")
}

func secret(s source) val {
	return masked(pick(s, "hunter2", "correct-horse", "s3cr3t")+chars(s, digitSet, 2), "secret", "<secret>")
}

func personal(s source) val {
	return masked(pick(s, "Main St 1", "Oak Avenue 22", "Canal Road 7"), "personal", "<personal>")
}

var slots = map[string]gen{
	"num": num, "id": id, "ip": ip, "str": str,
	"email": email, "phone": phone, "iban": iban, "card": card, "auth": auth,
	"jwt": jwt, "userinfo": userinfo, "token": token,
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
	jobStart = tmpl{level: "info", msg: "job started", fields: []kv{
		{"job", id},
		{"kind", oneOf("email-send", "report-build", "image-resize")},
		{"worker", oneOf("w1", "w2", "w3")},
	}}
	jobDone = tmpl{level: "info", msg: "job finished", fields: []kv{
		{"job", id},
		{"kind", oneOf("email-send", "report-build", "image-resize")},
		{"worker", oneOf("w1", "w2", "w3")},
		{"duration_ms", number(5, 900)},
	}}
	jobRetry = tmpl{level: "warn", msg: "job failed retrying in {num}", fields: []kv{
		{"job", id},
		{"kind", oneOf("email-send", "report-build", "image-resize")},
		{"worker", oneOf("w1", "w2", "w3")},
		{"attempt", number(2, 4)},
		{"error", oneOf("connection reset by peer", "upstream timeout")},
		{"token", secret},
		{"token2", secret},
	}}
	invoiceFailed = tmpl{level: "error", msg: "invoice sync failed after {num}", fields: []kv{
		{"job", id},
		{"kind", oneOf("invoice-sync")},
		{"reason", oneOf("remote rejected", "schema mismatch")},
		{"iban", iban},
		{"webhook", userinfo},
		{"password", oneOf("")},
	}}
	refundRejected = tmpl{level: "error", msg: "refund rejected for {iban}", fields: []kv{
		{"job", id},
	}}
	slowJob = tmpl{level: "warn", msg: "job exceeded soft limit of {num}", fields: []kv{
		{"job", id},
		{"client_ip", clientIP},
	}}
	callbackRejected = tmpl{level: "warn", msg: "callback rejected for {email} from {ip}", fields: []kv{
		{"reason", oneOf("bad signature", "unknown sender")},
	}}
	tokenRejected = tmpl{level: "warn", msg: "rejected callback with {token} retry after {num}", fields: []kv{
		{"worker", oneOf("w1", "w2", "w3")},
	}}
	authRejected = tmpl{level: "warn", msg: "callback rejected {auth}", fields: []kv{
		{"attempt", number(1, 3)},
	}}
	bearerExpired = tmpl{level: "warn", msg: "Bearer token expired", fields: []kv{
		{"worker", oneOf("w1", "w2", "w3")},
	}}
	jwtInvalid = tmpl{level: "error", msg: "token validation failed for {jwt}", fields: []kv{
		{"job", id},
	}}
	paymentDeclined = tmpl{level: "error", msg: "payment declined for card {card}", fields: []kv{
		{"contact", phone},
		{"owner", email},
	}}
	workerCrashed = tmpl{level: "fatal", msg: "worker crashed on {id}", fields: []kv{
		{"billing_address", personal},
		{"remote_address", clientIP},
		{"password", secret},
	}}
	queueDepth  = tmpl{level: "debug", msg: "queue depth {num}"}
	spanStarted = tmpl{level: "trace", msg: "span started {id}"}
	heartbeat   = tmpl{msg: "worker heartbeat", fields: []kv{{"worker", oneOf("w1", "w2", "w3")}}}
	idle        = tmpl{level: "info", msg: "worker idle", untimed: true}
)

var pool = []*tmpl{
	&jobStart, &jobDone, &jobRetry, &invoiceFailed, &slowJob, &callbackRejected, &tokenRejected,
	&authRejected, &bearerExpired, &jwtInvalid, &refundRejected, &paymentDeclined, &workerCrashed, &queueDepth, &spanStarted,
	&heartbeat, &idle,
}

var levelWords = map[string][]string{
	"fatal": {"fatal", "critical"}, "error": {"error", "err"}, "warn": {"warn", "warning"},
	"info": {"info", "notice"}, "debug": {"debug", "dbg"}, "trace": {"trace", "trc"},
}

type event struct {
	ms int64
	t  *tmpl
}

func realPlan() []event {
	skew := [...]int64{0, 1400, 300, 1800, 600}
	var ev []event
	add := func(t *tmpl) {
		ev = append(ev, event{int64(len(ev))*1000 + skew[len(ev)%len(skew)], t})
	}
	for j := range 120 {
		add(&jobStart)
		if j%40 == 7 {
			add(&bearerExpired)
		}
		switch {
		case j%4 == 3:
			add(&jobRetry)
			add(&jobRetry)
			add(&invoiceFailed)
		case j%10 == 0:
			add(&jobRetry)
			add(&jobDone)
		default:
			add(&jobDone)
		}
	}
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
	ev := make([]event, n)
	var ms int64
	for i := range ev {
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
		ev[i] = event{ms + int64(r.IntN(jitter+1)), t}
	}
	return ev
}

type rec struct {
	level       string
	ms          int64
	timed       bool
	tpl, sample string
}

func message(t *tmpl, s source) (text, tpl, sample string) {
	var texts, tpls, samples []string
	for _, tok := range strings.Fields(t.msg) {
		v := plain(tok, tok)
		if name, ok := strings.CutPrefix(tok, "{"); ok {
			v = slots[strings.TrimSuffix(name, "}")](s)
		}
		texts, tpls, samples = append(texts, v.text), append(tpls, v.tpl), append(samples, v.sample)
	}
	return strings.Join(texts, " "), strings.Join(tpls, " "), strings.Join(samples, " ")
}

func logfmtValue(v string) string {
	if v == "" || strings.ContainsAny(v, " =\"") {
		return strconv.Quote(v)
	}
	return v
}

func clip(sample string) string {
	runes := []rune(sample)
	if len(runes) <= sampleLimit {
		return sample
	}
	return string(runes[:sampleLimit-3]) + "..."
}

func render(t *tmpl, ms int64, s source) (string, rec) {
	text, tpl, sample := message(t, s)
	var parts []string
	at := ms
	add := func(key, value string) { parts = append(parts, key+"="+logfmtValue(value)) }
	if !t.untimed {
		micros := time.Duration(s.IntN(1000)) * time.Microsecond
		when := time.UnixMilli(ms).UTC().Add(micros).Format(microLayout)
		switch s.IntN(8) {
		case 0:
			when = strconv.FormatInt(ms, 10)
		case 1:
			when = fmt.Sprintf("%d.%06d", ms/1000, ms%1000*1000+int64(micros/time.Microsecond))
			if micros >= 500*time.Microsecond {
				at++
			}
		}
		add("ts", when)
	}
	if t.level != "" {
		add("level", pick(s, levelWords[t.level]...))
	}
	add("msg", text)
	for _, f := range t.fields {
		v := f.v(s)
		add(f.key, v.text)
		sample += " " + f.key + "=" + logfmtValue(v.sample)
	}
	return strings.Join(parts, " "), rec{t.level, at, !t.untimed, tpl, clip(sample)}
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

func facts(recs []rec) truth {
	t := truth{Sources: []any{}, Groups: []*groupFacts{}, Levels: map[string]int{}}
	for _, l := range []string{"fatal", "error", "warn", "info", "debug", "trace", "none"} {
		t.Levels[l] = 0
	}
	t.Input.Lines, t.Input.Records, t.Input.Formats.Logfmt = len(recs), len(recs), len(recs)
	groups := map[string]*groupFacts{}
	var lo, hi int64
	timed := 0
	for i, r := range recs {
		level := r.level
		if level == "" {
			level = "none"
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
		t.Time = &timeFacts{Earliest: stamp(lo), Latest: stamp(hi), SpanSeconds: float64(span) / 1000, Untimed: len(recs) - timed}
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

	out := bufio.NewWriter(os.Stdout)
	recs := make([]rec, len(events))
	for i, e := range events {
		var line string
		line, recs[i] = render(e.t, epoch+e.ms, s)
		fmt.Fprintln(out, line)
	}
	if err := out.Flush(); err != nil {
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
