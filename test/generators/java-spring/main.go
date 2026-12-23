// java-spring writes the log of a Spring Boot 3 service to stdout. Real mode
// writes the default console pattern; with -seed the output is one of three
// stacks chosen by the seed: that pattern, logback without configuration, or
// Spring Boot's structured logging in the logstash format. With -truth it also
// writes the facts digest must report for that log. Without flags the log is a
// fixed script.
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
	zoneLayout  = "2006-01-02T15:04:05.000-07:00"
	microLayout = "2006-01-02T15:04:05.000000Z"
	zoneMicro   = "2006-01-02T15:04:05.000000-07:00"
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
// expected sample (the mask). A json val is written as a raw JSON value.
type val struct {
	text, tpl, sample string
	json              bool
}

type gen func(source) val

func plain(text, tpl string) val { return val{text: text, tpl: tpl, sample: text} }

func masked(text, kind, mask string) val {
	return val{text: text, tpl: "<" + kind + ">", sample: mask}
}

func constant(text, tpl string) gen { return func(source) val { return plain(text, tpl) } }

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

func num(s source) val {
	t := strconv.Itoa(1 + s.IntN(9999))
	if s.IntN(3) == 0 {
		t += "." + chars(s, digitSet, 1)
	}
	return plain(t+pick(s, "", "ms", "s", "KB", "%"), "<num>")
}

func count(s source) val { return plain(strconv.Itoa(1+s.IntN(9)), "<num>") }

func millis(s source) val { return plain(strconv.Itoa(300+s.IntN(2700)), "<num>") }

func seconds(s source) val {
	return plain(fmt.Sprintf("%d.%03d", 1+s.IntN(9), s.IntN(1000)), "<num>")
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

var userinfoTargets = []struct{ scheme, rest, tplRest string }{
	{"https", "git.example.com/repo.git", "git.example.com/repo.git"},
	{"ssh", "git.example.com:22/repo.git", "git.example.com:<num>/repo.git"},
	{"jdbc:mysql", "db.internal:3306/shop", "db.internal:<num>/shop"},
}

func userinfo(s source) val {
	t := userinfoTargets[s.IntN(len(userinfoTargets))]
	user, mask := pick(s, "ci", "deploy", "app"), "***"
	if s.IntN(2) == 0 {
		user += ":" + pick(s, "s3cr3t", "hunter2")
		mask += ":***"
	}
	return val{
		text:   t.scheme + "://" + user + "@" + t.rest,
		tpl:    t.scheme + "://<userinfo>@" + t.tplRest,
		sample: t.scheme + "://" + mask + "@" + t.rest,
	}
}

func jdbcQuery(s source) val {
	const url, tplURL = "jdbc:postgresql://db.internal:5432/shop?user=app&password=", "jdbc:postgresql://db.internal:<num>/shop?user=app&password="
	return val{text: url + secret(s).text, tpl: tplURL + "<secret>", sample: url + "<secret>"}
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
	"num": num, "count": count, "ms": millis, "secs": seconds, "id": id, "str": str, "ip": ip,
	"pool": constant("HikariPool-1", "<id>"), "port": constant("8080", "<num>"),
	"email": email, "iban": iban, "card": card, "auth": auth, "jwt": jwt,
	"userinfo": userinfo, "jdbc": jdbcQuery, "token": token, "secret": secret,
}

type kv struct {
	key string
	v   gen
}

// exception is what logback prints after a record: an unindented exception
// line, then tab-indented frames and unindented cause lines.
type exception struct {
	header string
	frames []string
}

func (e *exception) lines() []string { return append([]string{e.header}, e.frames...) }

// tmpl is one kind of record. fields are the extra keys of the structured
// stack. A blank record is followed by an empty line in the Spring console
// layout. A stray trace is exception output from code that does not use the
// logger, so it belongs to whatever record precedes it. raw lines are written
// as they are.
type tmpl struct {
	level  string
	logger string
	msg    string
	fields []kv
	exc    *exception
	blank  bool
	stray  bool
	raw    []string
}

const (
	appLogger      = "com.example.shop.ShopApplication"
	webLogger      = "com.example.shop.web.OrderController"
	billingLogger  = "com.example.shop.billing.BillingClient"
	securityLogger = "com.example.shop.security.LoginListener"
	cacheLogger    = "com.example.shop.cache.CacheWarmer"
	jobLogger      = "com.example.shop.jobs.ReportJob"
	hikariPool     = "com.zaxxer.hikari.pool.HikariPool"
	hikariSource   = "com.zaxxer.hikari.HikariDataSource"
	tomcatServer   = "org.springframework.boot.web.embedded.tomcat.TomcatWebServer"
	tomcatService  = "org.apache.catalina.core.StandardService"
	servletLogger  = "org.apache.catalina.core.ContainerBase.[Tomcat].[localhost].[/].[dispatcherServlet]"
	taskLogger     = "org.springframework.scheduling.support.TaskUtils$LoggingErrorHandler"
)

var (
	dbTrace = &exception{
		header: "org.postgresql.util.PSQLException: The connection attempt failed.",
		frames: []string{
			"\tat org.postgresql.core.v3.ConnectionFactoryImpl.openConnectionImpl(ConnectionFactoryImpl.java:354)",
			"\tat com.zaxxer.hikari.pool.PoolBase.newConnection(PoolBase.java:359)",
			"Caused by: java.net.SocketTimeoutException: connect timed out",
			"\tat java.base/sun.nio.ch.NioSocketImpl.timedFinishConnect(NioSocketImpl.java:546)",
			"\t... 18 common frames omitted",
		},
	}
	servletTrace = &exception{
		header: "jakarta.servlet.ServletException: Request processing failed: java.lang.IllegalStateException: order store unavailable",
		frames: []string{
			"\tat org.springframework.web.servlet.FrameworkServlet.processRequest(FrameworkServlet.java:1014)",
			"\tat org.springframework.web.servlet.FrameworkServlet.doGet(FrameworkServlet.java:903)",
			"\tat jakarta.servlet.http.HttpServlet.service(HttpServlet.java:564)",
			"Caused by: java.lang.IllegalStateException: order store unavailable",
			"\tat com.example.shop.orders.OrderRepository.load(OrderRepository.java:48)",
			"\tat com.example.shop.web.OrderController.get(OrderController.java:31)",
			"\t... 52 common frames omitted",
		},
	}
	taskTrace = &exception{
		header: `java.lang.NullPointerException: Cannot invoke "String.length()" because "name" is null`,
		frames: []string{
			"\tat com.example.shop.jobs.ReportJob.build(ReportJob.java:77)",
			"\tat org.springframework.scheduling.support.ScheduledMethodRunnable.run(ScheduledMethodRunnable.java:84)",
			"\tat java.base/java.util.concurrent.FutureTask.run(FutureTask.java:317)",
		},
	}
	memoryTrace = &exception{
		header: "java.lang.OutOfMemoryError: Java heap space",
		frames: []string{
			"\tat java.base/java.util.Arrays.copyOf(Arrays.java:3512)",
			"\tat com.example.shop.jobs.ReportJob.collect(ReportJob.java:120)",
			"Caused by: java.lang.IllegalStateException: report too large",
			"\tat com.example.shop.jobs.ReportJob.check(ReportJob.java:109)",
			"\t... 9 common frames omitted",
		},
	}
	legacyTrace = &exception{
		header: "com.example.shop.legacy.ReportException: unsupported currency",
		frames: []string{
			"\tat com.example.shop.legacy.Converter.convert(Converter.java:88)",
			"\tat com.example.shop.legacy.Report.run(Report.java:41)",
			"Caused by: java.lang.NumberFormatException: For input string: \"EUR\"",
			"\tat java.base/java.lang.NumberFormatException.forInputString(NumberFormatException.java:67)",
			"\t... 2 more",
		},
	}
)

var (
	starting = tmpl{level: "info", logger: appLogger, msg: "Starting ShopApplication using Java 21.0.5"}
	profile  = tmpl{level: "info", logger: appLogger, msg: "No active profile set, using default profile"}
	tomcatUp = tmpl{level: "info", logger: tomcatServer, msg: "Tomcat initialized with port {port} (http)"}
	service  = tmpl{level: "info", logger: tomcatService, msg: "Starting service [Tomcat]"}
	rootCtx  = tmpl{level: "info", logger: appLogger, msg: "Root WebApplicationContext: initialization completed in {ms} ms"}
	poolUp   = tmpl{level: "info", logger: hikariSource, msg: "{pool} - Start completed."}
	tomcatOn = tmpl{level: "info", logger: tomcatServer, msg: "Tomcat started on port {port} (http)"}
	started  = tmpl{level: "info", logger: appLogger, msg: "Started ShopApplication in {secs} seconds"}

	accepted = tmpl{level: "info", logger: webLogger, msg: "Order {id} accepted in {num}", fields: []kv{
		{"request_id", id},
		{"client_ip", ip},
	}}
	cacheRefreshed = tmpl{level: "debug", logger: cacheLogger, msg: "Cache refreshed in {num}"}
	poolStats      = tmpl{level: "debug", logger: hikariPool, msg: "{pool} - Pool stats total={count} active={count} idle={count}"}
	spanStarted    = tmpl{level: "trace", logger: webLogger, msg: "span started {id}"}
	retry          = tmpl{level: "warn", logger: billingLogger, msg: "Billing call to {str} timed out, retry {count} after {num}"}
	slowQuery      = tmpl{level: "warn", logger: webLogger, msg: "Slow query on {str} took {num}", fields: []kv{
		{"user_email", email},
		{"customer_phone", phone},
	}}
	loginRejected = tmpl{level: "warn", logger: securityLogger, msg: "Login rejected for {email} from {ip}", fields: []kv{
		{"reason", oneOf("bad password", "unknown user")},
	}}
	keyDeprecated = tmpl{level: "warn", logger: billingLogger, msg: "API key {token} is deprecated"}
	bindRejected  = tmpl{level: "warn", logger: securityLogger, msg: "LDAP bind rejected password={secret}"}
	jwtInvalid    = tmpl{level: "warn", logger: securityLogger, msg: "JWT validation failed for {jwt}", fields: []kv{
		{"request_id", id},
	}}
	authRejected = tmpl{level: "warn", logger: billingLogger, msg: "Upstream rejected {auth}", fields: []kv{
		{"attempt", number(1, 3)},
	}}
	refundHeld = tmpl{level: "warn", logger: billingLogger, msg: "Refund held for iban {iban}", fields: []kv{
		{"billing_address", personal},
		{"customer_phone", phone},
	}}
	cardDeclined = tmpl{level: "warn", logger: billingLogger, msg: "Card {card} declined by issuer", fields: []kv{
		{"user_email", email},
	}}
	insecureURL = tmpl{level: "warn", logger: hikariSource, msg: "Datasource configured with {jdbc}"}
	dbFailed    = tmpl{level: "error", logger: hikariPool, msg: "{pool} - Exception during pool initialization.", exc: dbTrace}
	servletFail = tmpl{
		level:  "error",
		logger: servletLogger,
		msg:    "Servlet.service() for servlet [dispatcherServlet] in context with path [] threw exception [Request processing failed: java.lang.IllegalStateException: order store unavailable] with root cause",
		fields: []kv{{"request_id", id}, {"client_ip", ip}},
		exc:    servletTrace,
		blank:  true,
	}
	cloneFailed = tmpl{level: "error", logger: jobLogger, msg: "Clone failed for {userinfo}"}
	taskFailed  = tmpl{level: "error", logger: taskLogger, msg: "Unexpected error occurred in scheduled task", exc: taskTrace}
	outOfMemory = tmpl{level: "error", logger: jobLogger, msg: "Out of memory while building report", exc: memoryTrace}
	strayTrace  = tmpl{stray: true, exc: legacyTrace}

	shuttingDown = tmpl{level: "info", logger: appLogger, msg: "Commencing graceful shutdown. Waiting for active requests to complete"}
	shutdownDone = tmpl{level: "info", logger: appLogger, msg: "Graceful shutdown complete"}
	poolClosed   = tmpl{level: "info", logger: hikariSource, msg: "{pool} - Shutdown completed."}

	jvmWarning = tmpl{raw: []string{"OpenJDK 64-Bit Server VM warning: Sharing is only supported for boot loader classes because bootstrap classpath has been appended"}}
	banner     = tmpl{raw: []string{
		"",
		`  .   ____          _            __ _ _`,
		` /\\ / ___'_ __ _ _(_)_ __  __ _ \ \ \ \`,
		"( ( )\\___ | '_ | '_| | '_ \\/ _` | \\ \\ \\ \\",
		` \\/  ___)| |_)| | | | | || (_| |  ) ) ) )`,
		`  '  |____| .__|_| |_|_| |_\__, | / / / /`,
		` =========|_|==============|___/=/_/_/_/`,
		"",
		` :: Spring Boot ::                (v3.4.2)`,
		"",
	}}
)

var startup = []event{
	{40, &starting}, {90, &profile}, {420, &tomcatUp}, {450, &service}, {900, &rootCtx},
	{1500, &poolUp}, {2100, &tomcatOn}, {2200, &started},
}

var shutdown = []*tmpl{&shuttingDown, &shutdownDone, &poolClosed}

var pool = []*tmpl{
	&accepted, &cacheRefreshed, &poolStats, &spanStarted, &retry, &slowQuery, &loginRejected,
	&keyDeprecated, &bindRejected, &jwtInvalid, &authRejected, &refundHeld, &cardDeclined,
	&insecureURL, &dbFailed, &servletFail, &cloneFailed, &taskFailed, &outOfMemory, &strayTrace,
}

type variant int

const (
	springConsole variant = iota
	logbackDefault
	logstashJSON
	variants
)

type event struct {
	ms int64
	t  *tmpl
}

type plan struct {
	v      variant
	pid    string
	events []event
}

func series(t *tmpl, n int, start, step int64) []event {
	ev := make([]event, n)
	for i := range ev {
		ev[i] = event{start + int64(i)*step + int64(i)*137%1000, t}
	}
	return ev
}

func realPlan() plan {
	ev := []event{{0, &banner}}
	ev = append(ev, startup...)
	for _, p := range []struct {
		t        *tmpl
		n        int
		start, d int64
	}{
		{&accepted, 300, 3000, 2000},
		{&cacheRefreshed, 30, 6000, 20000},
		{&poolStats, 20, 9000, 30000},
		{&spanStarted, 40, 4500, 15000},
		{&retry, 12, 20000, 47000},
		{&slowQuery, 6, 61000, 90000},
		{&loginRejected, 5, 33000, 101000},
		{&keyDeprecated, 2, 70000, 330000},
		{&bindRejected, 3, 120000, 150000},
		{&jwtInvalid, 2, 80000, 250000},
		{&authRejected, 2, 140000, 190000},
		{&refundHeld, 2, 160000, 210000},
		{&cardDeclined, 2, 170000, 220000},
		{&insecureURL, 1, 5000, 0},
		{&servletFail, 8, 3*60000 + 5000, 61000},
		{&taskFailed, 3, 100000, 170000},
		{&strayTrace, 2, 250000, 130000},
		{&cloneFailed, 2, 200000, 300000},
		{&dbFailed, 25, 7*60000 + 10000, 1500},
		{&outOfMemory, 1, 9*60000 + 40000, 0},
	} {
		ev = append(ev, series(p.t, p.n, p.start, p.d)...)
	}
	for i, t := range shutdown {
		ev = append(ev, event{10*60000 + int64(i)*300, t})
	}
	sort.SliceStable(ev, func(i, j int) bool { return ev[i].ms < ev[j].ms })
	return plan{v: springConsole, pid: "4242", events: ev}
}

func randomPlan(r *rand.Rand, seed uint64) plan {
	p := plan{v: variant(seed % uint64(variants)), pid: strconv.Itoa(1000 + r.IntN(60000))}
	if r.IntN(3) == 0 {
		p.events = append(p.events, event{0, &jvmWarning})
	}
	if p.v != logbackDefault && r.IntN(2) == 0 {
		p.events = append(p.events, event{0, &banner})
	}
	p.events = append(p.events, startup...)

	chosen := []*tmpl{pool[0]}
	perm := r.Perm(len(pool) - 1)
	for _, i := range perm[:1+r.IntN(len(pool)-1)] {
		chosen = append(chosen, pool[1+i])
	}
	n := 200 + r.IntN(1800)
	jitter := r.IntN(3000)
	burst := chosen[1+r.IntN(len(chosen)-1)]
	burstStart, burstLen := r.IntN(n), 10+r.IntN(40)
	ms := int64(3000)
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
		p.events = append(p.events, event{ms + int64(r.IntN(jitter+1)), t})
	}
	if r.IntN(2) == 0 {
		for i, t := range shutdown {
			p.events = append(p.events, event{ms + 5000 + int64(i)*300, t})
		}
	}
	return p
}

type rec struct {
	level       string
	ms          int64
	timed, json bool
	tpl, sample string
}

type kind int

const (
	record kind = iota
	continuation
	blank
)

// out is one physical line.
type out struct {
	text string
	kind kind
	rec  *rec
}

type parts struct{ text, tpl, sample string }

// message fills the slots of a message. A static token is its own template:
// the messages hold no token that the template steps would change.
func message(t *tmpl, s source) parts {
	var texts, tpls, samples []string
	for _, tok := range strings.Fields(t.msg) {
		v := plain(tok, tok)
		if head, slot, ok := strings.Cut(tok, "{"); ok {
			v = slots[strings.TrimSuffix(slot, "}")](s)
			v.text, v.tpl, v.sample = head+v.text, head+v.tpl, head+v.sample
		}
		texts, tpls, samples = append(texts, v.text), append(tpls, v.tpl), append(samples, v.sample)
	}
	return parts{strings.Join(texts, " "), strings.Join(tpls, " "), strings.Join(samples, " ")}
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

// abbreviate shortens a logger name the way logback's %logger{n} does: leading
// segments shrink to their first character until the name is short enough.
func abbreviate(name string, target int) string {
	dot := strings.LastIndex(name, ".")
	if len(name) <= target || dot < 0 {
		return name
	}
	maxTrim := dot - max(target-(len(name)-dot), 0)
	var b strings.Builder
	trimmed, atStart, i := 0, true, 0
	for ; i < dot; i++ {
		c := name[i]
		switch {
		case c == '.':
			if trimmed >= maxTrim {
				b.WriteString(name[i:])
				return b.String()
			}
			b.WriteByte(c)
			atStart = true
		case atStart:
			b.WriteByte(c)
			atStart = false
		default:
			trimmed++
		}
	}
	b.WriteString(name[i:])
	return b.String()
}

func threadName(s source) string {
	switch s.IntN(6) {
	case 0:
		return "main"
	case 1:
		return "scheduling-1"
	case 2:
		return "task-1"
	}
	return "http-nio-8080-exec-" + strconv.Itoa(1+s.IntN(10))
}

func springRecord(t *tmpl, at time.Time, pid string, m parts, s source) (line string, r rec) {
	stamp := at.Format(stampLayout)
	if s.IntN(3) == 0 {
		stamp = at.In(time.FixedZone("", 2*3600)).Format(zoneLayout)
	}
	thread := fmt.Sprintf("[%15.15s]", threadName(s))
	logger := abbreviate(t.logger, 39)
	ctx := fmt.Sprintf("%s --- [shop] %s %-40s : ", pid, thread, logger)
	line = fmt.Sprintf("%s %5s %s%s", stamp, strings.ToUpper(t.level), ctx, m.text)
	r.tpl = m.tpl
	r.sample = m.sample
	r.timed = true
	return line, r
}

func logbackRecord(t *tmpl, at time.Time, m parts, s source) (line string, r rec) {
	logger := abbreviate(t.logger, 36)
	line = fmt.Sprintf("%s [%s] %-5s %s -- %s", at.Format("15:04:05.000"), threadName(s), strings.ToUpper(t.level), logger, m.text)
	r.tpl, r.sample = m.tpl, m.sample
	// a logger with brackets is not a plain token, so the header tail keeps it
	if strings.Trim(logger, alnumSet+"_.$") != "" {
		r.tpl, r.sample = logger+" -- "+m.tpl, logger+" -- "+m.sample
	}
	return line, r
}

var levelValues = map[string]string{"error": "40000", "warn": "30000", "info": "20000", "debug": "10000", "trace": "5000"}

type field struct {
	key, raw, sample string
	hidden           bool
}

func logstashRecord(t *tmpl, at time.Time, m parts, s source) (line string, r rec) {
	when := at.Add(time.Duration(s.IntN(1000)) * time.Microsecond)
	shown := when.Format(microLayout)
	if s.IntN(2) == 0 {
		shown = when.In(time.FixedZone("", 2*3600)).Format(zoneMicro)
	}
	word, thread := strings.ToUpper(t.level), threadName(s)
	level := field{"level", strconv.Quote(word), word, true}
	switch s.IntN(3) {
	case 1:
		level.key = "log.level"
	case 2:
		level = field{"log", `{"level":` + strconv.Quote(word) + `}`, "{...}", false}
	}
	fields := []field{
		{"@timestamp", strconv.Quote(shown), "", true},
		{"@version", `"1"`, "1", false},
		{"message", strconv.Quote(m.text), "", true},
		{"logger_name", strconv.Quote(t.logger), t.logger, false},
		{"thread_name", strconv.Quote(thread), thread, false},
		level,
		{"level_value", levelValues[t.level], levelValues[t.level], false},
	}
	for _, f := range t.fields {
		v := f.v(s)
		raw := v.text
		if !v.json {
			raw = strconv.Quote(v.text)
		}
		fields = append(fields, field{f.key, raw, v.sample, false})
	}
	if t.exc != nil {
		trace := strings.Join(t.exc.lines(), "\n")
		fields = append(fields, field{"stack_trace", strconv.Quote(trace), trace, false})
	}
	var written []string
	sample := m.sample
	for _, f := range fields {
		written = append(written, strconv.Quote(f.key)+":"+f.raw)
		if !f.hidden {
			sample += " " + f.key + "=" + sampleValue(f.sample)
		}
	}
	return "{" + strings.Join(written, ",") + "}", rec{tpl: m.tpl, sample: sample, timed: true, json: true}
}

func tail(lines []string) []out {
	outs := make([]out, len(lines))
	for i, l := range lines {
		outs[i] = out{text: l, kind: continuation}
	}
	return outs
}

// rawLines are written as they are and carry no time or level. An indented
// line is a continuation of the record before it, if there is one.
func rawLines(lines []string, seen bool) []out {
	var outs []out
	for _, l := range lines {
		switch {
		case l == "":
			outs = append(outs, out{kind: blank})
		case seen && strings.HasPrefix(l, " "):
			outs = append(outs, out{text: l, kind: continuation})
		default:
			outs = append(outs, out{text: l, kind: record, rec: &rec{tpl: l, sample: l}})
			seen = true
		}
	}
	return outs
}

func render(t *tmpl, ms int64, p plan, s source, seen bool) []out {
	switch {
	case t.raw != nil:
		return rawLines(t.raw, seen)
	case t.stray:
		if !seen {
			log.Fatal("a stray trace needs a record before it")
		}
		return tail(t.exc.lines())
	}
	m, at := message(t, s), time.UnixMilli(ms).UTC()
	var line string
	var r rec
	switch p.v {
	case springConsole:
		line, r = springRecord(t, at, p.pid, m, s)
	case logbackDefault:
		line, r = logbackRecord(t, at, m, s)
	default:
		line, r = logstashRecord(t, at, m, s)
	}
	r.level, r.ms, r.sample = t.level, ms, clip(r.sample)
	outs := []out{{text: line, kind: record, rec: &r}}
	if p.v == logstashJSON {
		return outs
	}
	if t.blank && p.v == springConsole {
		outs = append(outs, out{kind: blank})
	}
	if t.exc != nil {
		outs = append(outs, tail(t.exc.lines())...)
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
		switch o.kind {
		case blank:
			continue
		case continuation:
			t.Input.Continuations++
			continue
		}
		r := o.rec
		t.Input.Records++
		if r.json {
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
	p := realPlan()
	if random {
		r := rand.New(rand.NewPCG(seed, 0))
		s, p = r, randomPlan(r, seed)
	}

	w := bufio.NewWriter(os.Stdout)
	var outs []out
	seen := false
	for _, e := range p.events {
		for _, o := range render(e.t, epoch+e.ms, p, s, seen) {
			outs = append(outs, o)
			seen = seen || o.kind == record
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
