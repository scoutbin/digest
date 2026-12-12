package main

import (
	"fmt"
	"time"
)

const diskPattern = `no space left|errno\W*28|enospc|disk\W+(is\W+)?(full|space)|out of (disk|space)|spool.{0,30}(full|space)`

func diskFull(b *builder) {
	span := 40 * time.Minute
	end := b.start.Add(span)
	line := func(t time.Time, name, lvl, msg string) string {
		return fmt.Sprintf("%s - %s - %s - %s", t.UTC().Format("2006-01-02 15:04:05,000"), name, lvl, msg)
	}
	py := func(name, lvl, format string, args ...func() any) tmpl {
		return func(t time.Time) string {
			vals := make([]any, len(args))
			for i, a := range args {
				vals[i] = a()
			}
			return line(t, name, lvl, fmt.Sprintf(format, vals...))
		}
	}
	num := func(lo, hi int) func() any { return func() any { return b.intn(lo, hi) } }
	bid := func() any { return b.hex(8) }

	tc := b.at(span, 0.4, 0.6)
	b.scatter(b.start, end, 1000,
		w(5, py("ingest.worker", "INFO", "Processed batch %s: %d records in %dms", bid, num(50, 500), num(20, 900))),
		w(4, py("ingest.queue", "INFO", "Fetched %d messages from queue 'events'", num(10, 500))),
		w(4, py("ingest.spool", "DEBUG", "Wrote segment seg-%06d.dat (%d bytes)", num(1, 99999), num(1000, 900000))),
		w(1, py("ingest.http", "WARNING", "Schema registry slow (%dms)", num(800, 3000))),
		w(1, py("ingest.config", "WARNING", "Deprecated setting BATCH_TIMEOUT used, use INGEST_BATCH_TIMEOUT")),
		w(1, func(t time.Time) string {
			return line(t, "ingest.queue", "WARNING", "Retrying receive after transient error (attempt 1/3)") + "\n" +
				line(t.Add(150*time.Millisecond), "ingest.queue", "INFO", "Receive succeeded on attempt 2")
		}),
	)
	b.scatter(b.start, end, 60, w(1, py("ingest.schema", "ERROR", "Dropped malformed record: missing field 'ts' (offset %d)", num(1, 999999))))

	for _, t := range b.causeTimes(tc, b.intn(4, 6), 2*time.Minute) {
		b.addCause(t, line(t, "ingest.spool", "ERROR", fmt.Sprintf("Failed to write spool segment /var/lib/ingest/spool/seg-%06d.dat", b.intn(1, 99999)))+`
Traceback (most recent call last):
  File "/app/ingest/spool.py", line 71, in append
    fh.write(payload)
  File "/app/ingest/spool.py", line 33, in write
    self._fh.flush()
OSError: [Errno 28] No space left on device`)
	}
	from := tc.Add(2 * time.Second)
	b.scatter(from, end, 120, w(1, func(t time.Time) string {
		return line(t, "ingest.batch", "ERROR", fmt.Sprintf("Batch %s failed after 3 attempts: spool not writable", b.hex(8))) + `
Traceback (most recent call last):
  File "/app/ingest/worker.py", line 142, in process_batch
    self.spool.append(batch)
  File "/app/ingest/spool.py", line 77, in append
    raise SpoolUnavailable("spool not writable")
ingest.spool.SpoolUnavailable: spool not writable`
	}))
	b.scatter(from, end, 80, w(1, py("ingest.queue", "WARNING", "Backlog growing: %d messages pending (threshold 1000)", num(1000, 90000))))
	b.scatter(from, end, 80, w(1, py("ingest.consumer", "WARNING", "Consumer lag %ds behind head (partition %d)", num(30, 900), num(0, 7))))
}
