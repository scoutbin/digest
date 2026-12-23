// dotnet-console writes the log of an ASP.NET Core service to stdout. The log
// is one of three layouts: the console logger with category lines, the console
// logger in single-line mode with a UTC timestamp, or Serilog's compact JSON.
// With -truth it also writes the facts digest must report for that log. Without
// flags the log is a fixed script in the first layout; with -seed the layout is
// the seed modulo three and the log is generated from the seed.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"hash/crc32"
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
	digitSet    = "0123456789"
	hexSet      = "0123456789abcdef"
	connSet     = "0123456789ABCDEFGHIJKLMNOPQRSTUV"
	lowerSet    = "abcdefghijklmnopqrstuvwxyz"
	alnumSet    = digitSet + "ABCDEFGHIJKLMNOPQRSTUVWXYZ" + lowerSet
	stampLayout = "2006-01-02T15:04:05.000Z"
	padding     = "      "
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
// expected sample (the mask). A slot that is a JSON number in compact JSON has
// json set. field is the mask when the slot sits under a credential key and
// differs from the mask in a message.
type val struct {
	text, tpl, sample, field string
	json                     bool
}

type gen func(source) val

func plain(text, tpl string) val { return val{text: text, tpl: tpl, sample: text} }

func masked(text, kind, mask string) val {
	return val{text: text, tpl: "<" + kind + ">", sample: mask}
}

func (v val) fieldSample() string {
	if v.field != "" {
		return v.field
	}
	return v.sample
}

func oneOf(xs ...string) gen {
	return func(s source) val { x := pick(s, xs...); return plain(x, x) }
}

func constant(text, tpl string) gen {
	return func(source) val { return plain(text, tpl) }
}

func number(lo, hi int) gen {
	return func(s source) val {
		n := strconv.Itoa(lo + s.IntN(hi-lo+1))
		return val{text: n, tpl: "<num>", sample: n, json: true}
	}
}

func decimal(lo, hi int) gen {
	return func(s source) val {
		n := strconv.Itoa(lo+s.IntN(hi-lo+1)) + "." + chars(s, digitSet, 4)
		return val{text: n, tpl: "<num>", sample: n, json: true}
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

func path(s source) val {
	kind := pick(s, "orders", "customers")
	return plain(fmt.Sprintf("/api/%s/%d", kind, 1+s.IntN(99999)), "/api/"+kind+"/<num>")
}

func connection(s source) val { return plain("0HN"+chars(s, connSet, 10), "<id>") }

func batch(s source) val {
	return plain("batch_"+chars(s, digitSet, 1)+chars(s, hexSet, 7), "<id>")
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

func email(s source) val {
	tld := pick(s, "com", "org", "io", "nl")
	shown := tld
	if s.IntN(2) == 0 {
		shown = strings.ToUpper(tld)
	}
	local, domain := pick(s, "jane.doe", "j_smith", "admin"), pick(s, "example", "mail.example")
	return masked(local+"@"+domain+"."+shown, "email", "***@***."+tld)
}

// parameters are the logged command parameters, which EF Core writes with the
// values in single quotes when sensitive data logging is on. digest masks the
// value of an anonymous bind as personal data. In the template the comma
// between the binds goes with the value in front of it.
func parameters(s source) val {
	e, p := email(s), secret(s)
	return val{
		text:   "@p0='" + e.text + "', @p1='" + p.text + "'",
		tpl:    "@p0=<personal>, @p1=<personal>",
		sample: "@p0='" + e.sample + "', @p1='<personal>'",
	}
}

func userinfo(s source) val {
	scheme := pick(s, "https", "http")
	hosts := []struct{ text, tpl string }{{"hooks.example.org:8443", "hooks.example.org:<num>"}, {"billing.example.com", "billing.example.com"}}
	host := hosts[s.IntN(len(hosts))]
	path := pick(s, "/hook", "/events")
	rest, tplRest := "@"+host.text+path, "@"+host.tpl+path
	user, mask := pick(s, "ci", "deploy"), "***"
	if s.IntN(2) == 0 {
		user += ":" + pick(s, "s3cr3t", "hunter2")
		mask += ":***"
	}
	return val{text: scheme + "://" + user + rest, tpl: scheme + "://<userinfo>" + tplRest, sample: scheme + "://" + mask + rest}
}

func apiKey(s source) val {
	return val{text: "sk_live_" + chars(s, alnumSet, 20) + chars(s, digitSet, 1), tpl: "<token>", sample: "<token>", field: "<secret>"}
}

func secret(s source) val {
	return masked(pick(s, "hunter", "correct-horse", "swordfish"), "secret", "<secret>")
}

// slots are the holes of a message, named like the properties of a Serilog
// message template.
var slots = map[string]gen{
	"Protocol": constant("HTTP/1.1", "HTTP/<num>"), "Method": oneOf("GET", "POST"),
	"RequestPath": path, "StatusCode": number(200, 204), "Elapsed": decimal(1, 120),
	"ContentType": constant("application/json;+charset=utf-8", "application/json;+charset=utf-8"),
	"Took":        decimal(1000, 9000), "ConnectionId": connection, "Candidates": number(1, 3),
	"Millis": number(1, 40), "Parameters": parameters,
	"CommandType": constant("'Text'", "<str>"), "CommandTimeout": constant("'30'", "<str>"),
	"OrderId": number(1, 99999), "GatewayLine": number(40, 120), "ServiceLine": number(40, 400),
	"BatchId": batch, "Email": email, "ClientIp": ip, "ApiKey": apiKey, "Password": secret,
	"Remote": userinfo,
}

// tmpl is one kind of record. msg is a message template with {Name} holes;
// more holds further message lines and exc the lines of the exception as
// Exception.ToString writes them. A tmpl without a level is a line the
// console logger did not write.
type tmpl struct {
	level    string
	category string
	event    int
	msg      string
	more     []string
	exc      []string
}

var sql = []string{
	"SELECT [c].[Id], [c].[Name]",
	"FROM [Customers] AS [c]",
	"WHERE [c].[Contact] = @p0",
}

const command = "({Millis}ms) [Parameters=[{Parameters}], CommandType={CommandType}, CommandTimeout={CommandTimeout}]"

var (
	building        = tmpl{msg: "Building..."}
	listening       = tmpl{level: "info", category: "Microsoft.Hosting.Lifetime", event: 14, msg: "Now listening on: http://localhost:5000"}
	started         = tmpl{level: "info", category: "Microsoft.Hosting.Lifetime", msg: "Application started. Press Ctrl+C to shut down."}
	environment     = tmpl{level: "info", category: "Microsoft.Hosting.Lifetime", msg: "Hosting environment: Production"}
	contentRoot     = tmpl{level: "info", category: "Microsoft.Hosting.Lifetime", msg: "Content root path: /app"}
	contextReady    = tmpl{level: "debug", category: "Microsoft.EntityFrameworkCore.Infrastructure", event: 10403, msg: "Entity Framework Core 8.0.4 initialized ShopContext using provider Npgsql.EntityFrameworkCore.PostgreSQL:8.0.4 with options: None"}
	shutdown        = tmpl{level: "info", category: "Microsoft.Hosting.Lifetime", msg: "Application is shutting down..."}
	requestStarting = tmpl{level: "info", category: "Microsoft.AspNetCore.Hosting.Diagnostics", event: 1, msg: "Request starting {Protocol} {Method} http://localhost:5000{RequestPath} - -"}
	requestFinished = tmpl{level: "info", category: "Microsoft.AspNetCore.Hosting.Diagnostics", event: 2, msg: "Request finished {Protocol} {Method} http://localhost:5000{RequestPath} - {StatusCode} - {ContentType} {Elapsed}ms"}
	connStarted     = tmpl{level: "debug", category: "Microsoft.AspNetCore.Server.Kestrel.Connections", event: 1, msg: "Connection id {ConnectionId} started."}
	candidates      = tmpl{level: "trace", category: "Microsoft.AspNetCore.Routing.Matching.DfaMatcher", event: 1001, msg: "{Candidates} candidate(s) found for the request path {RequestPath}"}
	executed        = tmpl{level: "info", category: "Microsoft.EntityFrameworkCore.Database.Command", event: 20101, msg: "Executed DbCommand " + command, more: sql}
	slowRequest     = tmpl{level: "warn", category: "Shop.Api.Middleware.RequestTiming", msg: "Slow request {Method} {RequestPath} took {Took}ms"}
	loginRejected   = tmpl{level: "warn", category: "Shop.Api.Auth.LoginService", msg: "Login rejected for {Email} from {ClientIp}"}
	keyDeprecated   = tmpl{level: "warn", category: "Shop.Api.Auth.ApiKeyHandler", msg: "API key {ApiKey} is deprecated"}
	bindRejected    = tmpl{level: "warn", category: "Shop.Api.Directory.LdapClient", msg: "Directory bind rejected password={Password}"}
	orderFailed     = tmpl{
		level:    "error",
		category: "Shop.Api.Orders.OrderService",
		msg:      "Order {OrderId} failed",
		exc: []string{
			"System.InvalidOperationException: Order {OrderId} failed ---> System.TimeoutException: Gateway did not respond",
			"   at Shop.Api.Payments.Gateway.Charge(Decimal amount) in /src/Shop.Api/Payments/Gateway.cs:line {GatewayLine}",
			"   --- End of inner exception stack trace ---",
			"   at Shop.Api.Orders.OrderService.Place(Int32 orderId) in /src/Shop.Api/Orders/OrderService.cs:line {ServiceLine}",
			"   at Shop.Api.Orders.OrdersController.Post(OrderRequest request)",
		},
	}
	commandFailed = tmpl{level: "error", category: "Microsoft.EntityFrameworkCore.Database.Command", event: 20102, msg: "Failed executing DbCommand " + command, more: sql}
	unhandled     = tmpl{
		level:    "error",
		category: "Microsoft.AspNetCore.Diagnostics.ExceptionHandlerMiddleware",
		event:    1,
		msg:      "An unhandled exception has occurred while executing the request.",
		exc: []string{
			"System.NullReferenceException: Object reference not set to an instance of an object.",
			"   at Shop.Api.Orders.OrdersController.Get(Int32 id)",
			"   at Microsoft.AspNetCore.Mvc.Infrastructure.ControllerActionInvoker.InvokeActionMethodAsync()",
		},
	}
	deliveryFailed = tmpl{
		level:    "error",
		category: "Shop.Api.Webhooks.Dispatcher",
		msg:      "Webhook delivery failed for {Remote}",
		exc: []string{
			"System.Net.Http.HttpRequestException: Connection refused",
			"   at System.Net.Http.HttpConnectionPool.ConnectAsync()",
		},
	}
	workerStopped = tmpl{
		level:    "fatal",
		category: "Shop.Api.Workers.OutboxWorker",
		event:    9,
		msg:      "Outbox worker stopped after batch {BatchId}",
		exc: []string{
			"System.OutOfMemoryException: Insufficient memory to continue the execution of the program.",
			"   at Shop.Api.Workers.OutboxWorker.ExecuteAsync(CancellationToken stoppingToken)",
		},
	}
)

var startup = []*tmpl{&listening, &started, &environment, &contentRoot, &contextReady}

var pool = []*tmpl{
	&requestFinished, &requestStarting, &connStarted, &candidates, &executed, &slowRequest, &loginRejected,
	&keyDeprecated, &bindRejected, &orderFailed, &commandFailed, &unhandled, &deliveryFailed, &workerStopped,
}

var (
	levelWords = map[string]string{"trace": "trce", "debug": "dbug", "info": "info", "warn": "warn", "error": "fail", "fatal": "crit"}
	// Serilog leaves the level out for information.
	compactLevels = map[string]string{"trace": "Verbose", "debug": "Debug", "warn": "Warning", "error": "Error", "fatal": "Fatal"}
)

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
	ev := []event{{0, &building}}
	for i, t := range startup {
		ev = append(ev, event{1000 + int64(i)*3, t})
	}
	for _, p := range []struct {
		t        *tmpl
		n        int
		start, d int64
	}{
		{&requestStarting, 110, 5000, 5000},
		{&requestFinished, 110, 5120, 5000},
		{&connStarted, 40, 3000, 15000},
		{&candidates, 30, 4000, 20000},
		{&executed, 60, 5050, 10000},
		{&slowRequest, 12, 20000, 47000},
		{&loginRejected, 5, 33000, 101000},
		{&keyDeprecated, 2, 70000, 330000},
		{&bindRejected, 3, 120000, 150000},
		{&unhandled, 4, 60000, 130000},
		{&commandFailed, 3, 90000, 200000},
		{&deliveryFailed, 2, 200000, 300000},
		{&orderFailed, 25, 7*60000 + 10000, 1500},
		{&workerStopped, 1, 9*60000 + 40000, 0},
		{&shutdown, 1, 10 * 60000, 0},
	} {
		ev = append(ev, series(p.t, p.n, p.start, p.d)...)
	}
	sort.SliceStable(ev, func(i, j int) bool { return ev[i].ms < ev[j].ms })
	return ev
}

// randomPlan draws the run. text is set for the console layouts, which can
// also carry a line that is not a log record.
func randomPlan(r *rand.Rand, text bool) []event {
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
	if text && r.IntN(2) == 0 {
		ev = append(ev, event{0, &building})
	}
	for i, t := range startup {
		ev = append(ev, event{int64(i), t})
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
	if r.IntN(2) == 0 {
		ev = append(ev, event{ms + int64(r.IntN(1000)), &shutdown})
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

// part is one filled line: as written, as template and as sample.
type part struct{ text, tpl, sample string }

func join(sep string, ps ...part) part {
	var texts, tpls, samples []string
	for _, p := range ps {
		texts, tpls, samples = append(texts, p.text), append(tpls, p.tpl), append(samples, p.sample)
	}
	return part{strings.Join(texts, sep), strings.Join(tpls, " "), strings.Join(samples, sep)}
}

// filler fills the holes of one record. A name has one value in the whole
// record, as the same property has in a log event.
type filler struct {
	s    source
	vals map[string]val
}

func newFiller(s source) *filler { return &filler{s, map[string]val{}} }

func (f *filler) val(name string) val {
	v, ok := f.vals[name]
	if !ok {
		v = slots[name](f.s)
		f.vals[name] = v
	}
	return v
}

func hole(tok string) (head, name, tail string, ok bool) {
	head, rest, ok := strings.Cut(tok, "{")
	if !ok {
		return head, "", "", false
	}
	name, tail, _ = strings.Cut(rest, "}")
	return head, name, tail, true
}

func holes(msg string) (names []string) {
	for _, tok := range strings.Fields(msg) {
		if _, name, _, ok := hole(tok); ok {
			names = append(names, name)
		}
	}
	return names
}

// line fills one line, keeping its indentation. With template set the holes
// stay as they are, as in a Serilog message template. A secret hole is the
// exception: digest masks the value of a sensitive key=value pair whatever it is.
func (f *filler) line(msg string, template bool) part {
	body := strings.TrimLeft(msg, " ")
	indent := msg[:len(msg)-len(body)]
	var texts, tpls, samples []string
	for _, tok := range strings.Fields(body) {
		text, tpl, sample := tok, tok, tok
		if head, name, tail, ok := hole(tok); ok {
			v := f.val(name)
			unit := tail
			if v.tpl == "<num>" {
				unit = strings.TrimLeft(tail, lowerSet)
			}
			switch {
			case !template:
				text, tpl, sample = head+v.text+tail, head+v.tpl+unit, head+v.sample+tail
			case v.tpl == "<secret>":
				tpl, sample = head+v.tpl+tail, head+v.sample+tail
			}
		}
		texts, tpls, samples = append(texts, text), append(tpls, tpl), append(samples, sample)
	}
	return part{indent + strings.Join(texts, " "), strings.Join(tpls, " "), indent + strings.Join(samples, " ")}
}

func (f *filler) lines(ls []string) []part {
	ps := make([]part, len(ls))
	for i, l := range ls {
		ps[i] = f.line(l, false)
	}
	return ps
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

func categoryLine(t *tmpl) string { return fmt.Sprintf("%s[%d]", t.category, t.event) }

// twoLine is the default layout of the console logger: the level and category
// on one line, then the message and the exception indented. Older runtimes
// write the exception without indentation.
func twoLine(t *tmpl, ms int64, s source) []out {
	f := newFiller(s)
	head := categoryLine(t)
	body := f.lines(append([]string{t.msg}, t.more...))
	exc := f.lines(t.exc)
	indented := s.IntN(2) == 0
	r := &rec{level: t.level, ms: ms, tpl: head + " " + body[0].tpl, sample: clip(head + " " + body[0].sample)}
	outs := []out{{levelWords[t.level] + ": " + head, r}}
	for _, p := range body {
		outs = append(outs, out{padding + p.text, nil})
	}
	for _, p := range exc {
		line := p.text
		if indented {
			line = padding + line
		}
		outs = append(outs, out{line, nil})
	}
	return outs
}

// singleLine is the single-line layout of the console logger: newlines in the
// message and the exception become spaces, and the line starts with a UTC
// timestamp.
func singleLine(t *tmpl, ms int64, s source) []out {
	f := newFiller(s)
	head := categoryLine(t)
	p := join(" ", append([]part{{head, head, head}}, slices.Concat(f.lines(append([]string{t.msg}, t.more...)), f.lines(t.exc))...)...)
	stamp := time.UnixMilli(ms).UTC().Format("2006-01-02 15:04:05.000")
	return []out{{stamp + " " + levelWords[t.level] + ": " + p.text, &rec{t.level, ms, true, p.tpl, clip(p.sample)}}}
}

// compact is Serilog's compact JSON. The message is the template with the
// values as properties, or the rendered message.
func compact(t *tmpl, ms int64, s source) []out {
	f := newFiller(s)
	rendered := s.IntN(2) == 0
	msg := f.line(t.msg, !rendered)
	at := time.UnixMilli(ms).UTC().Format("2006-01-02T15:04:05.000") + fmt.Sprintf("%04d", s.IntN(10000)) + "Z"
	key := "@mt"
	if rendered {
		key = "@m"
	}
	fields := []string{`"@t":` + strconv.Quote(at), strconv.Quote(key) + ":" + strconv.Quote(msg.text)}
	sample := msg.sample
	add := func(name, raw, shown string) {
		fields = append(fields, strconv.Quote(name)+":"+raw)
		sample += " " + name + "=" + shown
	}
	if t.level != "info" {
		fields = append(fields, `"@l":`+strconv.Quote(compactLevels[t.level]))
	}
	if len(t.exc) > 0 {
		exc := join("\n", f.lines(t.exc)...)
		add("@x", strconv.Quote(exc.text), sampleValue(exc.sample))
	}
	id := fmt.Sprintf("%08x", crc32.ChecksumIEEE([]byte(t.msg)))
	add("@i", strconv.Quote(id), id)
	for _, name := range holes(t.msg) {
		v := f.val(name)
		raw := v.text
		if !v.json {
			raw = strconv.Quote(v.text)
		}
		add(name, raw, sampleValue(v.fieldSample()))
	}
	if t.event != 0 {
		add("EventId", fmt.Sprintf(`{"Id":%d}`, t.event), "{...}")
	}
	add("SourceContext", strconv.Quote(t.category), sampleValue(t.category))
	return []out{{"{" + strings.Join(fields, ",") + "}", &rec{t.level, ms, true, msg.tpl, clip(sample)}}}
}

var layouts = []struct {
	render func(*tmpl, int64, source) []out
	json   bool
}{{twoLine, false}, {singleLine, false}, {compact, true}}

func render(layout int, t *tmpl, ms int64, s source) []out {
	if t.level == "" {
		return []out{{t.msg, &rec{ms: ms}}}
	}
	return layouts[layout].render(t, ms, s)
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

func facts(outs []out, jsonLines bool) truth {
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
		if jsonLines {
			t.Input.Formats.JSON++
		} else {
			t.Input.Formats.Text++
		}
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
	layout := 0
	events := realPlan()
	if random {
		layout = int(seed % uint64(len(layouts)))
		r := rand.New(rand.NewPCG(seed, 0))
		s, events = r, randomPlan(r, !layouts[layout].json)
	}

	w := bufio.NewWriter(os.Stdout)
	var outs []out
	for _, e := range events {
		for _, o := range render(layout, e.t, epoch+e.ms, s) {
			outs = append(outs, o)
			fmt.Fprintln(w, o.text)
		}
	}
	if err := w.Flush(); err != nil {
		log.Fatal(err)
	}

	if *truthPath != "" {
		b, err := json.Marshal(facts(outs, layouts[layout].json))
		if err == nil {
			err = os.WriteFile(*truthPath, append(b, '\n'), 0o644)
		}
		if err != nil {
			log.Fatal(err)
		}
	}
}
