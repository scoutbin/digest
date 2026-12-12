package main

import (
	"fmt"
	"time"
)

const decoyPattern = `migration\W+lock|lock\W+held|another\W+instance|split.brain|leader\W+election`

func jsonLine(t time.Time, level, svc, msg string, kv ...any) string {
	return object(append([]any{"time", stamp(t), "level", level, "service", svc, "msg", msg}, kv...)...)
}

func textLine(t time.Time, level, svc, msg string) string {
	return fmt.Sprintf("%s %-5s [%s] %s", t.UTC().Format("2006-01-02 15:04:05.000"), level, svc, msg)
}

func loudDecoy(b *builder) {
	span := 3 * time.Hour
	end := b.start.Add(span)
	sku := func() string { return fmt.Sprintf("sku:%d", b.intn(1000, 99999)) }

	gwInfo := func(t time.Time) string {
		return jsonLine(t, "INFO", "api-gateway", "request completed", "req_id", "req_"+b.hex(8), "path", b.pick("/v1/items", "/v1/cart", "/v1/search"), "status", 200, "duration_ms", b.intn(2, 220))
	}
	invInfo := func(t time.Time) string {
		return logfmt(t, "info", "stock updated", "service", "inventory", "sku", sku(), "delta", fmt.Sprint(b.intn(-5, 20)))
	}
	b.scatter(b.start, end, 24000,
		w(6, gwInfo),
		w(4, invInfo),
		w(3, func(t time.Time) string {
			return textLine(t, "INFO", "notifier", "Sent notification n-"+b.hex(8)+" via "+b.pick("email", "sms", "push"))
		}),
		w(2, func(t time.Time) string {
			return textLine(t, "INFO", "scheduler", "Job "+b.pick("nightly-reconcile", "cache-warm", "report-rollup")+" finished in "+fmt.Sprint(b.intn(1, 90))+"s")
		}),
		w(3, func(t time.Time) string {
			return jsonLine(t, "DEBUG", "api-gateway", "upstream response", "req_id", "req_"+b.hex(8), "upstream", "inventory", "duration_ms", b.intn(1, 90))
		}),
		w(1, func(t time.Time) string {
			return jsonLine(t, "WARN", "api-gateway", "slow request", "req_id", "req_"+b.hex(8), "duration_ms", b.intn(1000, 4000))
		}),
		w(1, func(t time.Time) string {
			return logfmt(t, "warn", "deprecated sku format", "service", "inventory", "sku", sku())
		}),
		w(1, func(t time.Time) string {
			return textLine(t, "WARN", "notifier", "SMTP timeout, retrying (attempt 1/3)") + "\n" +
				textLine(t.Add(200*time.Millisecond), "INFO", "notifier", "SMTP send succeeded on attempt 2")
		}),
	)
	b.scatter(b.start, end, 3000, w(1, func(t time.Time) string {
		return jsonLine(t, "ERROR", "api-gateway", "cache miss for key sku:"+fmt.Sprint(b.intn(1000, 99999)), "req_id", "req_"+b.hex(8))
	}))
	b.scatter(b.start, end, 1500, w(1, func(t time.Time) string {
		return logfmt(t, "error", "cache miss for key sku:"+fmt.Sprint(b.intn(1000, 99999)), "service", "inventory")
	}))

	tc := b.at(span, 0.6, 0.8)
	holder := "scheduler-" + b.hex(6)
	for i, t := range b.causeTimes(tc, b.intn(2, 4), 40*time.Second) {
		msg := "migration lock held by another instance (holder=" + holder + "), leader election lost"
		level := "FATAL"
		if i > 0 {
			level = "ERROR"
		}
		b.addCause(t, textLine(t, level, "scheduler", msg))
	}
	from := tc.Add(2 * time.Second)
	to := tc.Add(25 * time.Minute)
	b.scatter(from, to, 70, w(1, func(t time.Time) string {
		return textLine(t, "ERROR", "scheduler", "Job "+b.pick("nightly-reconcile", "cache-warm", "report-rollup")+" skipped: scheduler is paused")
	}))
	b.scatter(from, to, 50, w(1, func(t time.Time) string {
		return textLine(t, "ERROR", "scheduler", "Heartbeat to coordinator rejected (status 409)")
	}))
}

func healthy(b *builder) {
	span := 2 * time.Hour
	end := b.start.Add(span)
	svcs := []string{"api", "billing", "search", "notifier", "auth"}
	svc := func() string { return svcs[b.r.IntN(len(svcs))] }
	b.scatter(b.start, end, 29000,
		w(8, func(t time.Time) string {
			return jsonLine(t, "INFO", svc(), "request completed", "req_id", "req_"+b.hex(8), "status", 200, "duration_ms", b.intn(2, 250))
		}),
		w(3, func(t time.Time) string {
			return jsonLine(t, "INFO", svc(), "cache refreshed", "entries", b.intn(100, 9000))
		}),
		w(4, func(t time.Time) string {
			return jsonLine(t, "DEBUG", svc(), "db query", "rows", b.intn(0, 300), "duration_ms", b.intn(1, 40))
		}),
		w(1, func(t time.Time) string {
			return jsonLine(t, "WARN", svc(), "slow request", "req_id", "req_"+b.hex(8), "duration_ms", b.intn(1000, 3500))
		}),
		w(1, func(t time.Time) string {
			return jsonLine(t, "WARN", svc(), "deprecated api version used", "client", fmt.Sprintf("app-%d", b.intn(1, 40)))
		}),
		w(1, func(t time.Time) string {
			return jsonLine(t, "WARN", svc(), "upstream call slow, retrying", "attempt", 1) + "\n" +
				jsonLine(t.Add(180*time.Millisecond), "INFO", svc(), "retry succeeded", "attempt", 2)
		}),
	)
	for range b.intn(8, 16) {
		t := b.between(b.start, end)
		s := svc()
		b.add(t, jsonLine(t, "ERROR", s, b.pick("upstream request failed", "connection reset by peer", "lock wait timeout"), "attempt", 1)+"\n"+
			jsonLine(t.Add(250*time.Millisecond), "INFO", s, "retry succeeded", "attempt", 2))
	}
}
