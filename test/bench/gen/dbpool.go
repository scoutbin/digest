package main

import (
	"fmt"
	"time"
)

const dbPoolPattern = `exhaust|saturat|starv|report.{0,10}quer|slow.{0,10}quer|long.running`

const hikariTrace = `org.springframework.dao.DataAccessResourceFailureException: Unable to acquire JDBC Connection
	at org.springframework.orm.jpa.vendor.HibernateJpaDialect.convertHibernateAccessException(HibernateJpaDialect.java:259)
	at org.springframework.orm.jpa.vendor.HibernateJpaDialect.translateExceptionIfPossible(HibernateJpaDialect.java:233)
	at org.springframework.orm.jpa.JpaTransactionManager.doBegin(JpaTransactionManager.java:430)
	at com.example.orders.service.OrderService.createOrder(OrderService.java:87)
	at com.example.orders.web.OrderController.create(OrderController.java:54)
	... 38 common frames omitted
Caused by: org.hibernate.exception.JDBCConnectionException: Unable to acquire JDBC Connection
	at org.hibernate.exception.internal.SQLStateConversionDelegate.convert(SQLStateConversionDelegate.java:100)
	at org.hibernate.resource.jdbc.internal.LogicalConnectionManagedImpl.acquireConnectionIfNeeded(LogicalConnectionManagedImpl.java:116)
	... 52 common frames omitted
Caused by: java.sql.SQLTransientConnectionException: HikariPool-1 - Connection is not available, request timed out after %dms.
	at com.zaxxer.hikari.pool.HikariPool.createTimeoutException(HikariPool.java:696)
	at com.zaxxer.hikari.pool.HikariPool.getConnection(HikariPool.java:197)
	at com.zaxxer.hikari.pool.HikariPool.getConnection(HikariPool.java:162)
	at com.zaxxer.hikari.HikariDataSource.getConnection(HikariDataSource.java:128)
	... 56 common frames omitted`

func dbPool(b *builder) {
	span := 6 * time.Hour
	end := b.start.Add(span)
	exec := func() string { return fmt.Sprintf("nio-8080-exec-%d", b.intn(1, 9)) }
	line := func(t time.Time, lvl, thread, logger, msg string) string {
		return fmt.Sprintf("%s %5s 1 --- [%15s] %-40s : %s", stamp(t), lvl, thread, logger, msg)
	}
	web := func(lvl, logger, format string, args ...func() any) tmpl {
		return func(t time.Time) string {
			vals := make([]any, len(args))
			for i, a := range args {
				vals[i] = a()
			}
			return line(t, lvl, exec(), logger, fmt.Sprintf(format, vals...))
		}
	}
	rid := func() any { return b.hex(12) }
	num := func(lo, hi int) func() any { return func() any { return b.intn(lo, hi) } }
	const (
		orders = "c.e.orders.web.OrderController"
		pool   = "com.zaxxer.hikari.pool.HikariPool"
		report = "c.e.orders.report.ReportService"
	)

	ts := b.at(span, 0.5, 0.7)
	tc := ts.Add(time.Duration(b.intn(25, 50)) * time.Second)
	te := tc.Add(time.Duration(b.intn(35, 50)) * time.Minute)

	b.scatter(b.start, end, 225000,
		w(5, web("INFO", orders, "Created order ord-%s for customer %d (requestId=%s)", rid, num(1000, 99999), rid)),
		w(5, web("INFO", "c.e.orders.web.AccessLog", "GET /api/orders/%d completed in %dms status=200 requestId=%s", num(1, 900000), num(3, 180), rid)),
		w(3, web("INFO", "c.e.orders.client.InventoryClient", "Reserved %d units of sku-%d", num(1, 9), num(1000, 9999))),
		w(2, web("INFO", "c.e.orders.messaging.ShipmentListener", "Received shipment event shp-%s for order ord-%s", rid, rid)),
		w(5, func(t time.Time) string {
			active := b.intn(0, 5)
			return line(t, "DEBUG", "HikariPool-1 housekeeper", pool, fmt.Sprintf("HikariPool-1 - Pool stats (total=20, active=%d, idle=%d, waiting=0)", active, 20-active))
		}),
		w(4, web("DEBUG", "org.hibernate.SQL", "select o1_0.id,o1_0.status from orders o1_0 where o1_0.customer_id=? limit ?")),
		w(1, web("WARN", "c.e.orders.web.AccessLog", "Slow request: GET /api/orders/search took %dms (threshold 1000ms)", num(1000, 4000))),
		w(1, web("WARN", orders, "Deprecated endpoint /v1/orders called by client app-%d; use /v2/orders", num(1, 40))),
		w(1, func(t time.Time) string {
			return line(t, "WARN", exec(), "c.e.orders.client.PaymentClient", "Payment gateway call failed (attempt 1/3), retrying in 200ms: Read timed out") + "\n" +
				line(t.Add(220*time.Millisecond), "INFO", exec(), "c.e.orders.client.PaymentClient", "Payment gateway call succeeded on attempt 2")
		}),
	)
	b.scatter(b.start, end, 900, w(1, web("ERROR", "c.e.orders.notify.EmailNotifier", "Failed to send confirmation email for order ord-%s: 421 Mailbox temporarily unavailable", rid)))

	for i := 1; i <= 20; i++ {
		thread := fmt.Sprintf("report-exec-%d", i)
		started := ts.Add(time.Duration(i) * 300 * time.Millisecond)
		b.add(started, line(started, "INFO", thread, report, fmt.Sprintf("Started revenue report partition %d/20 (range=365d)", i)))
		slow := ts.Add(time.Duration(b.intn(20, 40)) * time.Second)
		b.add(slow, line(slow, "WARN", thread, report, fmt.Sprintf("Report query still running after %ds on partition %d/20, holding 1 pooled connection", int(slow.Sub(ts).Seconds()), i)))
	}
	for _, t := range b.causeTimes(tc, b.intn(10, 14), 3*time.Minute) {
		if t.After(te) {
			break
		}
		b.addCause(t, line(t, "WARN", "HikariPool-1 housekeeper", pool, fmt.Sprintf("HikariPool-1 - Pool exhausted: active=20, idle=0, waiting=%d, max=20 (no connections available)", b.intn(10, 250))))
	}
	b.add(te, line(te, "INFO", exec(), report, fmt.Sprintf("Revenue report cancelled by operator after %ds", int(te.Sub(ts).Seconds()))))

	from := tc.Add(2 * time.Second)
	b.scatter(from, te, 3500, w(1, func(t time.Time) string {
		return line(t, "ERROR", exec(), "c.e.orders.service.OrderService", fmt.Sprintf("Failed to create order for customer %d (requestId=%s)", b.intn(1000, 99999), b.hex(12))) + "\n" +
			fmt.Sprintf(hikariTrace, 30000+b.r.IntN(3))
	}))
	b.scatter(from, te, 3500, w(1, web("ERROR", "c.e.orders.web.GlobalExceptionHandler", "Request failed: POST /api/orders -> 503 Service Unavailable (requestId=%s)", rid)))
	b.scatter(from, te, 2000, w(1, web("WARN", orders, "Returning 503 with Retry-After: 5 to client app-%d", num(1, 40))))
}
