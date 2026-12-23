// node-pino writes the log of a Node.js service to stdout, as one of two
// stacks: pino with pino-http, followed by the stderr of an uncaught exception,
// or winston with its JSON format. With -truth it also writes the facts digest
// must report for that log. Without flags the log is the fixed pino script;
// with -seed it is generated from the seed, and the seed modulo the number of
// variants picks the stack.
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
type val struct {
	text, tpl, sample string
	json              bool
}

type gen func(source) val

func plain(text, tpl string) val { return val{text: text, tpl: tpl, sample: text} }

func masked(text, kind, mask string) val { return val{text: text, tpl: "<" + kind + ">", sample: mask} }

func oneOf(xs ...string) gen {
	return func(s source) val { x := pick(s, xs...); return plain(x, x) }
}

func number(lo, hi int) gen {
	return func(s source) val {
		n := strconv.Itoa(lo + s.IntN(hi-lo+1))
		return val{text: n, tpl: n, sample: n, json: true}
	}
}

func literal(text, sample string) gen {
	return func(source) val { return val{text: text, tpl: text, sample: sample, json: true} }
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

// prop is the quoted property of a TypeError, which ends the message.
func prop(source) val { return plain("'id')", "<str>)") }

func uuid(s source) val {
	h := chars(s, "abcdef", 1) + chars(s, hexSet, 31)
	text := strings.Join([]string{h[:8], h[8:12], h[12:16], h[16:20], h[20:]}, "-")
	if s.IntN(2) == 0 {
		text = strings.ToUpper(text)
	}
	return plain(text, "<id>")
}

func pod(s source) val {
	name := pick(s, "web", "billing", "worker-queue")
	return plain(name+"-"+chars(s, digitSet, 1)+chars(s, hexSet, 8)+"-"+chars(s, lowerSet+digitSet, 5), "<id>")
}

func route(s source) val {
	text := fmt.Sprintf("/api/v1/users/%d/orders/%s?page=%d", 1+s.IntN(99999), id(s).text, 1+s.IntN(50))
	return plain(text, "/api/v1/users/<num>/orders/<id>?page=<num>")
}

func status(s source) val {
	return plain(pick(s, "200", "201", "204"), "<num>")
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
	return val{text: "https://" + user + rest, tpl: "https://<userinfo>" + tplRest, sample: "https://" + mask + rest}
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

// request is the req object of pino-http, with the headers a client sent.
func request(s source) val {
	headers := fmt.Sprintf(`"host":"api.example.com","user-agent":%q,"accept":"*/*"`, pick(s, "curl/8.7.1", "Mozilla/5.0", "okhttp/4.12.0"))
	if s.IntN(2) == 0 {
		headers += `,"authorization":` + strconv.Quote(auth(s).text)
	}
	text := fmt.Sprintf(`{"id":%d,"method":%q,"url":%q,"query":{},"params":{},"headers":{%s},"remoteAddress":%q,"remotePort":%d}`,
		1+s.IntN(99999), pick(s, "GET", "POST"), pick(s, "/api/orders", "/api/users", "/healthz"), headers, ip(s).text, 1024+s.IntN(60000))
	return val{text: text, sample: "{...}", json: true}
}

func response(codes ...int) gen {
	return func(s source) val {
		text := fmt.Sprintf(`{"statusCode":%d,"headers":{"content-type":"application/json; charset=utf-8","content-length":"%d"}}`,
			codes[s.IntN(len(codes))], 20+s.IntN(2000))
		return val{text: text, sample: "{...}", json: true}
	}
}

var slots = map[string]gen{
	"num": num, "id": id, "ip": ip, "str": str, "uuid": uuid, "pod": pod, "route": route, "status": status,
	"prop": prop, "email": email, "card": card, "auth": auth, "jwt": jwt, "userinfo": userinfo, "token": token,
}

type kv struct {
	key string
	v   gen
}

// tmpl is one kind of record. The level is the canonical one, empty for none.
// A winston level that is not canonical is written as word. A failure carries
// an Error: the err object of pino, or the stack of winston, whose message is
// the cause, or the log message when there is no cause.
type tmpl struct {
	level   string
	word    string
	msg     string
	fields  []kv
	failure bool
	cause   string
}

var (
	access = tmpl{level: "info", msg: "request completed", fields: []kv{
		{"req", request},
		{"res", response(200, 200, 201, 204)},
		{"responseTime", number(3, 120)},
	}}
	clientError = tmpl{level: "warn", msg: "request completed", fields: []kv{
		{"req", request},
		{"res", response(400, 401, 404, 429)},
		{"responseTime", number(1, 40)},
	}}
	requestErrored = tmpl{level: "error", msg: "request errored", failure: true, cause: "failed with status code 500", fields: []kv{
		{"req", request},
		{"res", response(500)},
		{"responseTime", number(5, 900)},
	}}
	httpAccess  = tmpl{level: "info", word: "http", msg: "GET {route} {status} - {num}"}
	slowRequest = tmpl{level: "warn", msg: "slow request GET {route} took {num}", fields: []kv{
		{"statusCode", number(200, 204)},
		{"clientIp", clientIP},
		{"userEmail", email},
		{"phone", phone},
		{"version", oneOf("1.2.3")},
	}}
	slowQuery = tmpl{level: "warn", msg: "slow database query on {str} took {num} in tx {uuid}", fields: []kv{
		{"city", oneOf("Zürich")},
		{"query", oneOf("SELECT o.id, o.total FROM orders o JOIN customers c ON c.id = o.customer_id WHERE c.region = 7 ORDER BY o.created_at DESC LIMIT 500")},
		{"apiKey", secret},
		{"iban", iban},
		{"cacheHit", literal("false", "false")},
		{"parent", literal("null", "null")},
		{"tags", literal(`["a","b"]`, "[...]")},
		{"headers", literal(`{"accept":"json"}`, "{...}")},
	}}
	upstreamTimeout = tmpl{level: "error", msg: "upstream timeout calling {ip} after {num}", failure: true, fields: []kv{
		{"remoteAddress", clientIP},
		{"authorization", auth},
		{"upstreamHost", oneOf("billing.internal")},
		{"attempt", number(1, 3)},
		{"refreshToken", secret},
	}}
	reconcileAborted = tmpl{level: "fatal", msg: "payment reconciliation aborted on {pod} for card {card}", failure: true, fields: []kv{
		{"billingAddress", personal},
		{"password", oneOf("")},
		{"version", oneOf("1.2.3")},
		{"exitCode", number(1, 3)},
	}}
	userSignedIn  = tmpl{level: "info", msg: "user {email} signed in"}
	loginRejected = tmpl{level: "warn", msg: "login rejected for {email} from {ip}", fields: []kv{
		{"reason", oneOf("bad password", "unknown user")},
	}}
	paymentDeclined = tmpl{level: "warn", msg: "payment declined for {email} card {card}", fields: []kv{
		{"orderId", number(1000, 9999)},
	}}
	tokenRejected = tmpl{level: "warn", msg: "rejected request with {token} retry after {num}", fields: []kv{
		{"route", oneOf("/api/orders")},
	}}
	authRejected = tmpl{level: "warn", msg: "upstream rejected {auth}", fields: []kv{
		{"attempt", number(1, 3)},
	}}
	jwtInvalid = tmpl{level: "error", msg: "token validation failed for {jwt}", failure: true, fields: []kv{
		{"requestId", id},
	}}
	cloneFailed = tmpl{level: "error", msg: "clone failed for {userinfo}", failure: true, fields: []kv{
		{"durationMs", number(3, 900)},
	}}
	cacheRefreshed = tmpl{level: "debug", msg: "cache refreshed in {num}", fields: []kv{
		{"owner", email},
	}}
	spanStarted = tmpl{level: "trace", msg: "span started {id}"}
	cacheProbe  = tmpl{level: "trace", word: "silly", msg: "cache probe {id} hit ratio {num}"}
	queryPlan   = tmpl{level: "trace", word: "verbose", msg: "planning query on {str}"}
)

var pinoLevels = map[string]int{"trace": 10, "debug": 20, "info": 30, "warn": 40, "error": 50, "fatal": 60}

// variant is one stack: its templates, how it writes a record, and whether the
// process ends in an uncaught exception.
type variant struct {
	pool    []*tmpl
	line    func(t *tmpl, ms int64, s source) (string, rec)
	crashes bool
}

var variants = []variant{
	{
		pool: []*tmpl{
			&access, &clientError, &requestErrored, &slowRequest, &slowQuery, &upstreamTimeout, &reconcileAborted,
			&userSignedIn, &loginRejected, &paymentDeclined, &tokenRejected, &authRejected, &jwtInvalid, &cloneFailed,
			&cacheRefreshed, &spanStarted,
		},
		line:    pinoLine,
		crashes: true,
	},
	{
		pool: []*tmpl{
			&httpAccess, &slowRequest, &slowQuery, &upstreamTimeout, &userSignedIn, &loginRejected, &paymentDeclined,
			&tokenRejected, &authRejected, &jwtInvalid, &cloneFailed, &cacheRefreshed, &cacheProbe, &queryPlan,
		},
		line: winstonLine,
	},
}

type event struct {
	ms int64
	t  *tmpl
}

func series(t *tmpl, n int, start, step int64) []event {
	ev := make([]event, n)
	for i := range ev {
		ev[i] = event{start + int64(i)*step + int64(i)*37%1000, t}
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
		{&access, 300, 0, 2000},
		{&clientError, 12, 15000, 47000},
		{&userSignedIn, 20, 5000, 29000},
		{&slowRequest, 8, 35000, 70000},
		{&slowQuery, 5, 50000, 110000},
		{&loginRejected, 5, 33000, 101000},
		{&paymentDeclined, 4, 80000, 140000},
		{&upstreamTimeout, 6, 120000, 61000},
		{&cloneFailed, 2, 200000, 300000},
		{&requestErrored, 40, 7*60000 + 10000, 1000},
		{&reconcileAborted, 1, 10*60000 + 2000, 0},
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

// rec is one record. The format is json or text.
type rec struct {
	format      string
	level       string
	ms          int64
	timed       bool
	tpl, sample string
}

// out is one physical line. A nil rec marks a continuation line, or a blank
// line when the text is empty.
type out struct {
	text string
	rec  *rec
}

func message(msg string, s source) (text, tpl, sample string) {
	var texts, tpls, samples []string
	for _, tok := range strings.Fields(msg) {
		v := plain(tok, tok)
		if name, ok := strings.CutPrefix(tok, "{"); ok {
			v = slots[strings.TrimSuffix(name, "}")](s)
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

// pair is one member of a JSON log line. Core members are the level, time and
// message, which the sample leaves out.
type pair struct {
	key, raw, shown string
	core            bool
}

func core(key, raw string) pair { return pair{key: key, raw: raw, core: true} }

func members(fields []kv, s source) []pair {
	pairs := make([]pair, len(fields))
	for i, f := range fields {
		v := f.v(s)
		raw := v.text
		if !v.json {
			raw = strconv.Quote(v.text)
		}
		pairs[i] = pair{key: f.key, raw: raw, shown: sampleValue(v.sample)}
	}
	return pairs
}

func encode(t *tmpl, ms int64, pairs []pair, tpl, sample string) (string, rec) {
	parts := make([]string, len(pairs))
	for i, p := range pairs {
		parts[i] = strconv.Quote(p.key) + ":" + p.raw
		if !p.core {
			sample += " " + p.key + "=" + p.shown
		}
	}
	return "{" + strings.Join(parts, ",") + "}", rec{"json", t.level, ms, true, tpl, clip(sample)}
}

var expressFrames = []string{
	"    at Layer.handle [as handle_request] (/app/node_modules/express/lib/router/layer.js:95:5)",
	"    at next (/app/node_modules/express/lib/router/route.js:149:13)",
	"    at Route.dispatch (/app/node_modules/express/lib/router/route.js:119:3)",
	"    at /app/node_modules/express/lib/router/index.js:284:15",
}

func stackFrames(s source) []string {
	first := fmt.Sprintf("    at %s (/app/src/%s.js:%d:%d)", pick(s, "handler", "Object.load", "async Repo.find"),
		pick(s, "routes/orders", "services/billing", "db/pool"), 10+s.IntN(300), 3+s.IntN(30))
	return append([]string{first}, expressFrames[:1+s.IntN(len(expressFrames))]...)
}

// failureText is the cause of a failure and its sample.
func failureText(t *tmpl, text, sample string) (string, string) {
	if t.cause != "" {
		return t.cause, t.cause
	}
	return text, sample
}

func pinoLine(t *tmpl, ms int64, s source) (string, rec) {
	text, tpl, sample := message(t.msg, s)
	pairs := []pair{core("level", strconv.Itoa(pinoLevels[t.level])), core("time", strconv.FormatInt(epoch+ms, 10))}
	fields := append([]kv{{"pid", number(100, 999)}, {"hostname", pod}}, t.fields...)
	pairs = append(pairs, members(fields, s)...)
	if t.failure {
		cause, _ := failureText(t, text, sample)
		stack := strings.Join(append([]string{"Error: " + cause}, stackFrames(s)...), "\n")
		raw := fmt.Sprintf(`{"type":"Error","message":%q,"stack":%q}`, cause, stack)
		pairs = append(pairs, pair{key: "err", raw: raw, shown: "{...}"})
	}
	pairs = append(pairs, core("msg", strconv.Quote(text)))
	return encode(t, ms, pairs, tpl, sample)
}

func winstonLine(t *tmpl, ms int64, s source) (string, rec) {
	text, tpl, sample := message(t.msg, s)
	word := t.word
	if word == "" {
		word = t.level
	}
	at := time.UnixMilli(epoch + ms).UTC().Format(stampLayout)
	pairs := []pair{core("level", strconv.Quote(word)), core("message", strconv.Quote(text)), core("timestamp", strconv.Quote(at))}
	pairs = append(pairs, members(append([]kv{{"service", oneOf("orders-api")}}, t.fields...), s)...)
	if t.failure {
		cause, shown := failureText(t, text, sample)
		frames := "\n" + strings.Join(stackFrames(s), "\n")
		pairs = append(pairs, pair{key: "stack", raw: strconv.Quote("Error: " + cause + frames), shown: sampleValue("Error: " + shown + frames)})
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i].key < pairs[j].key })
	return encode(t, ms, pairs, tpl, sample)
}

// crash is the stderr of an uncaught exception: the file and line, the source
// line with a caret, the error line, its frames and the Node.js trailer. The
// error line is fatal. A bare Error is read with its message after the name,
// any other name stays in the message.
type crash struct {
	file   string
	line   int
	source string
	caret  string
	name   string
	msg    string
	frames []string
}

var moduleFrames = []string{
	"    at Module._compile (node:internal/modules/cjs/loader:1554:14)",
	"    at Object..js (node:internal/modules/cjs/loader:1706:10)",
	"    at Module.load (node:internal/modules/cjs/loader:1289:32)",
	"    at Function._load (node:internal/modules/cjs/loader:1108:12)",
	"    at TracingChannel.traceSync (node:diagnostics_channel:322:14)",
	"    at wrapModuleLoad (node:internal/modules/cjs/loader:220:24)",
	"    at Function.executeUserEntryPoint [as runMain] (node:internal/modules/run_main:170:5)",
	"    at node:internal/main/run_main_module:36:49",
}

var crashes = []crash{
	{
		file: "/app/src/config.js", line: 42, source: "throw new Error('failed to fetch config from ' + remote);", caret: "^",
		name: "Error", msg: "failed to fetch config from {userinfo}",
		frames: append([]string{"    at Object.<anonymous> (/app/src/config.js:42:7)"}, moduleFrames...),
	},
	{
		file: "/app/src/jobs/cleanup.js", line: 31, source: "    const owner = job.owner.id;", caret: strings.Repeat(" ", 28) + "^",
		name: "TypeError", msg: "Cannot read properties of undefined (reading {prop}",
		frames: []string{
			"    at Timeout._onTimeout (/app/src/jobs/cleanup.js:31:28)",
			"    at listOnTimeout (node:internal/timers:594:17)",
			"    at process.processTimers (node:internal/timers:529:7)",
		},
	},
	{
		file: "file:///app/src/worker.mjs", line: 23, source: "    throw new Error('no handler registered for ' + queue);", caret: "    ^",
		name: "Error", msg: "no handler registered for {str}",
		frames: []string{
			"    at file:///app/src/worker.mjs:23:11",
			"    at ModuleJob.run (node:internal/modules/esm/module_job:271:25)",
			"    at async onImport.tracePromise.__proto__ (node:internal/modules/esm/loader:547:26)",
			"    at async asyncRunEntryPointWithESMLoader (node:internal/modules/run_main:116:5)",
		},
	},
}

func (c crash) lines(s source) []out {
	msg, bare := c.msg, c.name == "Error"
	if !bare {
		msg = c.name + ": " + msg
	}
	text, tpl, sample := message(msg, s)
	if bare {
		text = c.name + ": " + text
	}
	outs := []out{
		{fmt.Sprintf("%s:%d", c.file, c.line), nil},
		{c.source, nil},
		{c.caret, nil},
		{"", nil},
		{text, &rec{"text", "fatal", 0, false, tpl, clip(sample)}},
	}
	for _, f := range c.frames {
		outs = append(outs, out{f, nil})
	}
	return append(outs, out{"", nil}, out{"Node.js " + pick(s, "v22.11.0", "v22.12.0", "v22.13.1"), nil})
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
		if r.format == "json" {
			t.Input.Formats.JSON++
		} else {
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
			at := stamp(epoch + r.ms)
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
		t.Time = &timeFacts{Earliest: stamp(epoch + lo), Latest: stamp(epoch + hi), SpanSeconds: float64(span) / 1000, Untimed: t.Input.Records - timed}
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

	v := variants[0]
	var s source = new(fixedSource)
	events := realPlan()
	if random {
		r := rand.New(rand.NewPCG(seed, 0))
		v = variants[seed%uint64(len(variants))]
		s, events = r, randomPlan(r, v.pool)
	}

	var outs []out
	for _, e := range events {
		line, r := v.line(e.t, e.ms, s)
		outs = append(outs, out{line, &r})
	}
	if v.crashes {
		c := crashes[0]
		if random {
			c = crashes[s.IntN(len(crashes))]
		}
		outs = append(outs, c.lines(s)...)
	}

	w := bufio.NewWriter(os.Stdout)
	for _, o := range outs {
		fmt.Fprintln(w, o.text)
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
