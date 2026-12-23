// python-logging writes the log of a Python web service to stdout. The seed
// picks the stack: stdlib logging with tracebacks, structlog JSON, or gunicorn
// with uvicorn workers. With -truth it also writes the facts digest must report
// for that log. Without flags the log is a fixed script of the first stack; with
// -seed it is generated from the seed.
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
// the expected template (a kind placeholder for sensitive slots) and in the
// expected sample (the mask). A json value is written without quotes.
type val struct {
	text, tpl, sample string
	json              bool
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
		return val{text: n, tpl: n, sample: n, json: true}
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

func duration(s source) val {
	t := strconv.Itoa(1 + s.IntN(9999))
	if s.IntN(3) == 0 {
		t += "." + chars(s, digitSet, 1)
	}
	return plain(t+pick(s, "ms", "s"), "<num>")
}

func worker(s source) val { return plain(strconv.Itoa(1000+s.IntN(9000)), "<num>") }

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
	return val{text: text, tpl: "<ip>", sample: fmt.Sprintf("%x", h) + strings.Repeat(":*", 7)}
}

// client is the address and port of a peer in an access line.
func client(s source) val {
	first, port := 1+s.IntN(223), 1024+s.IntN(60000)
	text := fmt.Sprintf("%d.%d.%d.%d:%d", first, s.IntN(256), s.IntN(256), s.IntN(256), port)
	return val{text: text, tpl: "<ip>", sample: fmt.Sprintf("%d.*.*.*:%d", first, port)}
}

// pid is a process id in parentheses; the template masks the number after the colon.
var pid = func(s source) val {
	n := pick(s, "21", "22")
	return plain("(pid:"+n+")", "(pid:<num>)")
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
	return val{text: scheme + "://" + user + "@" + host.text + path, tpl: scheme + "://<userinfo>@" + host.tpl + path, sample: scheme + "://" + mask + "@" + host.text + path}
}

func token(s source) val {
	return masked("sk_live_"+chars(s, alnumSet, 20)+chars(s, digitSet, 1), "token", "<token>")
}

func secret(s source) val {
	return masked(pick(s, "hunter", "correct-horse", "swordfish"), "secret", "<secret>")
}

func personal(s source) val {
	return masked(pick(s, "Main St 1", "Oak Avenue 22", "Canal Road 7"), "personal", "<personal>")
}

var slots = map[string]gen{
	"duration": duration, "worker": worker, "id": id, "ip": ip, "str": str, "client": client, "pid": pid,
	"email": email, "iban": iban, "card": card, "userinfo": userinfo, "token": token, "secret": secret,
}

type kv struct {
	key string
	v   gen
}

// tmpl is one kind of record. A trace holds the lines after the record, in
// which a blank line is empty. Logging writes the logger and the trace as
// lines, structlog writes the fields and the trace as the exception string,
// and the server stack writes untimed records the way uvicorn does and the
// others the way gunicorn does.
type tmpl struct {
	level  string
	logger string
	msg    string
	fields []kv
	trace  []string
	// exceptionTpl is the template of the last trace line when it differs from the line itself.
	exceptionTpl string
	untimed      bool
}

var (
	typeErrorTrace = []string{
		"Traceback (most recent call last):",
		`  File "/srv/shop/app/views.py", line 88, in checkout`,
		"    total = compute_total(cart)",
		`  File "/srv/shop/app/pricing.py", line 41, in compute_total`,
		"    return sum(i.price * i.qty for i in cart.items)",
		"           ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^",
		"TypeError: unsupported operand type(s) for *: 'NoneType' and 'int'",
	}
	keyErrorTrace = []string{
		"Traceback (most recent call last):",
		`  File "/srv/shop/app/orders.py", line 63, in load_order`,
		"    return self.orders[order_id]",
		"           ~~~~~~~~~~~^^^^^^^^^^",
		"KeyError: 'order_id'",
	}
	refundTrace = []string{
		"Traceback (most recent call last):",
		`  File "/srv/shop/app/refunds.py", line 29, in refund`,
		"    amount = Decimal(raw_amount)",
		"             ^^^^^^^^^^^^^^^^^^^",
		"decimal.InvalidOperation: [<class 'decimal.ConversionSyntax'>]",
	}
	cacheTrace = []string{
		"Traceback (most recent call last):",
		`  File "/srv/shop/app/cache.py", line 34, in get`,
		"    return self.client.get(key)",
		"           ^^^^^^^^^^^^^^^^^^^^",
		"redis.exceptions.ConnectionError: Error connecting to cache:6379. Connection refused.",
	}
	handlingTrace = []string{
		"Traceback (most recent call last):",
		`  File "/srv/shop/app/payments.py", line 57, in capture`,
		`    response = self.client.post("/v1/charges", json=payload, timeout=5)`,
		"httpx.ConnectTimeout: timed out",
		"",
		"During handling of the above exception, another exception occurred:",
		"",
		"Traceback (most recent call last):",
		`  File "/srv/shop/app/payments.py", line 61, in capture`,
		`    raise PaymentError("gateway unavailable")`,
		"shop.errors.PaymentError: gateway unavailable",
	}
	causeTrace = []string{
		"Traceback (most recent call last):",
		`  File "/srv/shop/app/payments.py", line 112, in parse_receipt`,
		"    return json.loads(body)",
		"           ^^^^^^^^^^^^^^^^",
		"json.decoder.JSONDecodeError: Expecting value: line 1 column 1 (char 0)",
		"",
		"The above exception was the direct cause of the following exception:",
		"",
		"Traceback (most recent call last):",
		`  File "/srv/shop/app/payments.py", line 118, in charge`,
		"    receipt = parse_receipt(body)",
		`  File "/srv/shop/app/payments.py", line 114, in parse_receipt`,
		`    raise PaymentError("bad receipt") from exc`,
		"shop.errors.PaymentError: bad receipt",
	}
	databaseTrace = []string{
		"Traceback (most recent call last):",
		`  File "/srv/shop/app/db.py", line 19, in connect`,
		"    return psycopg2.connect(dsn)",
		"           ^^^^^^^^^^^^^^^^^^^^^",
		`psycopg2.OperationalError: connection to server at "db", port 5432 failed: Connection refused`,
	}
	asgiTrace = []string{
		"Traceback (most recent call last):",
		`  File "/srv/shop/.venv/lib/python3.12/site-packages/uvicorn/protocols/http/h11_impl.py", line 407, in run_asgi`,
		"    result = await app(self.scope, self.receive, self.send)",
		`  File "/srv/shop/app/routes.py", line 52, in get_order`,
		"    return orders[order_id]",
		"           ~~~~~~^^^^^^^^^^",
		"KeyError: 'missing'",
	}
	workerTrace = []string{
		"Traceback (most recent call last):",
		`  File "/srv/shop/.venv/lib/python3.12/site-packages/gunicorn/workers/sync.py", line 135, in handle`,
		"    self.handle_request(listener, req, client, addr)",
		`  File "/srv/shop/app/views.py", line 74, in report`,
		"    return total / count",
		"           ~~~~~~^~~~~~~",
		"ZeroDivisionError: division by zero",
	}
)

var (
	served = tmpl{level: "info", logger: "shop.web", msg: "GET /api/orders completed in {duration}", fields: []kv{
		{"method", oneOf("GET", "POST")},
		{"path", oneOf("/api/orders", "/api/users", "/healthz")},
		{"status", number(200, 204)},
		{"client_ip", ip},
	}}
	cacheRefreshed = tmpl{level: "debug", logger: "shop.cache", msg: "cache refreshed in {duration}"}
	slowQuery      = tmpl{level: "warn", logger: "shop.db", msg: "slow query on {str} took {duration}", fields: []kv{
		{"user_email", email},
		{"api_key", secret},
	}}
	loginRejected = tmpl{level: "warn", logger: "shop.auth", msg: "login rejected for {email} from {ip}", fields: []kv{
		{"reason", oneOf("bad password", "unknown user")},
	}}
	chargeRetry = tmpl{level: "warn", logger: "shop.payments", msg: "retrying charge token={secret} after {duration}", fields: []kv{
		{"attempt", number(1, 3)},
	}}
	keyDeprecated = tmpl{level: "warn", logger: "shop.auth", msg: "api key {token} is deprecated"}
	cacheDown     = tmpl{level: "warn", logger: "shop.cache", msg: "cache unavailable, falling back to database", trace: cacheTrace, exceptionTpl: "redis.exceptions.ConnectionError: Error connecting to cache:<num>. Connection refused."}
	checkoutError = tmpl{level: "error", logger: "shop.web", msg: "unhandled error while processing {id}", trace: typeErrorTrace, fields: []kv{
		{"authorization", auth},
	}}
	lookupFailed  = tmpl{level: "error", logger: "shop.orders", msg: "order lookup failed for {id}", trace: keyErrorTrace}
	refundFailed  = tmpl{level: "error", logger: "shop.payments", msg: "refund to {iban} failed", trace: refundTrace, fields: []kv{{"customer_email", email}}}
	captureFailed = tmpl{level: "error", logger: "shop.payments", msg: "payment capture failed for {id}", trace: handlingTrace}
	chargeFailed  = tmpl{level: "error", logger: "shop.payments", msg: "charge failed for {id}", trace: causeTrace}
	cloneFailed   = tmpl{level: "error", logger: "shop.git", msg: "clone failed for {userinfo}"}
	cardDeclined  = tmpl{level: "error", logger: "shop.payments", msg: "card {card} was declined", fields: []kv{{"billing_address", personal}}}
	workerAborted = tmpl{level: "fatal", logger: "shop.worker", msg: "database unreachable, worker exiting", trace: databaseTrace}
)

var (
	access      = tmpl{level: "info", untimed: true, msg: `{client} - "GET /api/orders HTTP/1.1" 200 OK`}
	booted      = tmpl{level: "info", msg: "Booting worker with pid: {worker}"}
	badRequest  = tmpl{level: "warn", untimed: true, msg: "Invalid HTTP request received."}
	appLogin    = tmpl{level: "warn", untimed: true, msg: "login rejected for {email} from {ip}"}
	asgiFailed  = tmpl{level: "error", untimed: true, msg: "Exception in ASGI application", trace: asgiTrace}
	appRefund   = tmpl{level: "error", untimed: true, msg: "refund to {iban} failed token={secret}"}
	killed      = tmpl{level: "warn", msg: "Worker {pid} was sent SIGKILL! Perhaps out of memory?"}
	requestFail = tmpl{level: "error", msg: "Error handling request /api/orders", trace: workerTrace}
	timedOut    = tmpl{level: "fatal", msg: "WORKER TIMEOUT {pid}"}
)

type variant struct {
	pool   []*tmpl
	render func(t *tmpl, ms int64, s source) []out
}

var variants = []variant{
	{[]*tmpl{
		&served, &cacheRefreshed, &slowQuery, &loginRejected, &chargeRetry, &keyDeprecated, &cacheDown,
		&checkoutError, &lookupFailed, &refundFailed, &captureFailed, &chargeFailed, &cloneFailed, &cardDeclined, &workerAborted,
	}, renderLogging},
	{[]*tmpl{
		&served, &cacheRefreshed, &slowQuery, &loginRejected, &chargeRetry, &keyDeprecated, &cacheDown,
		&checkoutError, &lookupFailed, &refundFailed, &captureFailed, &chargeFailed, &cloneFailed, &cardDeclined, &workerAborted,
	}, renderStructlog},
	{[]*tmpl{
		&access, &booted, &badRequest, &appLogin, &asgiFailed, &appRefund, &killed, &requestFail, &timedOut,
	}, renderServer},
}

var pyLevels = map[string]string{
	"fatal": "CRITICAL", "error": "ERROR", "warn": "WARNING", "info": "INFO", "debug": "DEBUG",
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
	var ev []event
	for _, p := range []struct {
		t        *tmpl
		n        int
		start, d int64
	}{
		{&served, 150, 123, 4000},
		{&cacheRefreshed, 30, 3000, 20000},
		{&slowQuery, 6, 61000, 90000},
		{&loginRejected, 5, 33000, 101000},
		{&chargeRetry, 4, 45000, 140000},
		{&keyDeprecated, 2, 70000, 330000},
		{&cacheDown, 4, 120000, 150000},
		{&checkoutError, 14, 7*60000 + 10000, 1500},
		{&lookupFailed, 5, 80000, 110000},
		{&refundFailed, 3, 150000, 200000},
		{&captureFailed, 2, 200000, 250000},
		{&chargeFailed, 2, 210000, 260000},
		{&cloneFailed, 2, 190000, 300000},
		{&cardDeclined, 3, 95000, 170000},
		{&workerAborted, 1, 9*60000 + 40000, 0},
	} {
		ev = append(ev, series(p.t, p.n, p.start, p.d)...)
	}
	sort.SliceStable(ev, func(i, j int) bool { return ev[i].ms < ev[j].ms })
	return ev
}

func randomPlan(r *rand.Rand, pool []*tmpl) []event {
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
	timed, json bool
	tpl, sample string
}

// out is one physical line. A nil rec marks a continuation line, or a blank
// line when the text is empty.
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

func sampleValue(v string) string {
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

// entry is a record line followed by its trace lines. A traceback after a
// record below error level cannot be told from an uncaught exception, so it
// is an untimed error record of its own whose message is the exception line.
func entry(t *tmpl, head string, ms int64, tpl, sample string) []out {
	outs := []out{{head, &rec{level: t.level, ms: ms, timed: !t.untimed, tpl: tpl, sample: clip(sample)}}}
	own := len(t.trace) > 0 && t.level != "error" && t.level != "fatal"
	for _, l := range t.trace {
		var r *rec
		if own && l == t.trace[0] {
			exception := t.trace[len(t.trace)-1]
			tpl := exception
			if t.exceptionTpl != "" {
				tpl = t.exceptionTpl
			}
			r = &rec{level: "error", tpl: tpl, sample: clip(exception)}
		}
		outs = append(outs, out{l, r})
	}
	return outs
}

func renderLogging(t *tmpl, ms int64, s source) []out {
	text, tpl, sample := message(t, s)
	at := time.UnixMilli(ms).UTC().Format("2006-01-02 15:04:05,000")
	return entry(t, at+" - "+t.logger+" - "+pyLevels[t.level]+" - "+text, ms, tpl, sample)
}

func renderStructlog(t *tmpl, ms int64, s source) []out {
	text, tpl, sample := message(t, s)
	at := time.UnixMilli(ms).UTC().Add(time.Duration(s.IntN(1000)) * time.Microsecond)
	var parts []string
	add := func(key, raw string) { parts = append(parts, strconv.Quote(key)+": "+raw) }
	for _, f := range t.fields {
		v := f.v(s)
		raw := v.text
		if !v.json {
			raw = strconv.Quote(v.text)
		}
		add(f.key, raw)
		sample += " " + f.key + "=" + sampleValue(v.sample)
	}
	add("event", strconv.Quote(text))
	add("level", strconv.Quote(strings.ToLower(pyLevels[t.level])))
	add("timestamp", strconv.Quote(at.Format(microLayout)))
	if len(t.trace) > 0 {
		exception := strings.Join(t.trace, "\n")
		add("exception", strconv.Quote(exception))
		sample += " exception=" + sampleValue(exception)
	}
	return []out{{"{" + strings.Join(parts, ", ") + "}", &rec{level: t.level, ms: ms, timed: true, json: true, tpl: tpl, sample: clip(sample)}}}
}

// renderServer writes gunicorn's error log, which stamps whole seconds, and
// uvicorn's prefixed lines, which carry no time.
func renderServer(t *tmpl, ms int64, s source) []out {
	text, tpl, sample := message(t, s)
	word := pyLevels[t.level]
	if t.untimed {
		return entry(t, fmt.Sprintf("%-10s%s", word+":", text), ms, tpl, sample)
	}
	ms -= ms % 1000
	at := time.UnixMilli(ms).UTC().Format("2006-01-02 15:04:05 -0700")
	return entry(t, fmt.Sprintf("[%s] [%d] [%s] %s", at, 1000+s.IntN(9000), word, text), ms, tpl, sample)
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
			if o.text != "" {
				t.Input.Continuations++
			}
			continue
		}
		t.Input.Records++
		if r.json {
			t.Input.Formats.JSON++
		} else {
			t.Input.Formats.Text++
		}
		t.Levels[r.level]++
		if r.timed {
			if timed == 0 || r.ms < lo {
				lo = r.ms
			}
			if timed == 0 || r.ms > hi {
				hi = r.ms
			}
			timed++
		}
		if r.level != "warn" && r.level != "error" && r.level != "fatal" {
			continue
		}
		key := r.level + "\x00" + r.tpl
		g := groups[key]
		if g == nil {
			g = &groupFacts{Level: r.level, Template: r.tpl, Sample: r.sample, First: loc{"-", i + 1}}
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
	v, events := variants[0], realPlan()
	if random {
		r := rand.New(rand.NewPCG(seed, 0))
		v = variants[seed%uint64(len(variants))]
		s, events = r, randomPlan(r, v.pool)
	}

	w := bufio.NewWriter(os.Stdout)
	var outs []out
	for _, e := range events {
		for _, o := range v.render(e.t, epoch+e.ms, s) {
			outs = append(outs, o)
			fmt.Fprintln(w, o.text)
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
