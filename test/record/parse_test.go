package record_test

import (
	"strings"
	"testing"
	"time"

	"github.com/scoutbin/digest/internal/record"
)

const (
	noon   = "2026-03-01T12:00:00Z"
	noonMs = "2026-03-01T12:00:00.123Z"

	// wholeLine as a message means the message is the entire line.
	wholeLine = "<whole line>"
)

// parseCase is one line and the record it must parse to. The zero format is
// text, the zero level is none and an empty time means untimed.
type parseCase struct {
	name    string
	line    string
	format  record.Format
	time    string
	level   record.Level
	message string
}

func TestParse(t *testing.T) {
	testcases := []parseCase{
		{name: "json", line: `{"time":"2026-03-01T12:00:00Z","level":"error","msg":"db timeout"}`, format: record.FormatJSON, time: noon, level: record.LevelError, message: "db timeout"},
		{name: "logfmt", line: `time=2026-03-01T12:00:00Z level=error msg="db timeout"`, format: record.FormatLogfmt, time: noon, level: record.LevelError, message: "db timeout"},
		{name: "text", line: `2026-03-01T12:00:00Z ERROR db timeout`, time: noon, level: record.LevelError, message: "db timeout"},

		{name: "json key priority and message fallback", line: `{"ts":"2026-03-01T12:00:00Z","timestamp":"1999-01-01T00:00:00Z","lvl":"crit","message":"x","msg":"y"}`, format: record.FormatJSON, time: noon, level: record.LevelFatal, message: "y"},
		{name: "json dotted level key", line: `{"log.level":"warning","message":"slow"}`, format: record.FormatJSON, level: record.LevelWarn, message: "slow"},
		{name: "json pino number", line: `{"level":50,"msg":"boom"}`, format: record.FormatJSON, level: record.LevelError, message: "boom"},
		{name: "json unknown pino number", line: `{"level":55,"msg":"boom"}`, format: record.FormatJSON, message: "boom"},
		{name: "fail is not a json level", line: `{"level":"fail","msg":"x"}`, format: record.FormatJSON, message: "x"},
		{name: "dbug is not a json level", line: `{"level":"dbug","msg":"x"}`, format: record.FormatJSON, message: "x"},
		{name: "trce is not a logfmt level", line: `level=trce msg=x`, format: record.FormatLogfmt, message: "x"},
		{name: "dbug is not a logfmt level", line: `time=2026-03-01T12:00:00Z level=dbug msg=x`, format: record.FormatLogfmt, time: noon, message: "x"},
		{name: "unknown first level key, later keys ignored", line: `{"level":"loud","lvl":"error","msg":"x"}`, format: record.FormatJSON, message: "x"},
		{name: "json no message", line: `{"level":"info"}`, format: record.FormatJSON, level: record.LevelInfo, message: ""},
		{name: "logfmt number is not a level", line: `level=50 msg=boom`, format: record.FormatLogfmt, message: "boom"},
		{name: "logfmt level alias", line: `lvl=EMERG msg=down`, format: record.FormatLogfmt, level: record.LevelFatal, message: "down"},
		{name: "logfmt escapes", line: `msg="say \"hi\"\tnow" level=dbg`, format: record.FormatLogfmt, level: record.LevelDebug, message: "say \"hi\"\tnow"},

		{name: "clef message template without level is info", line: `{"@t":"2026-03-01T12:00:00.1234567Z","@mt":"Order {OrderId} placed","OrderId":42}`, format: record.FormatJSON, time: noonMs, level: record.LevelInfo, message: "Order {OrderId} placed"},
		{name: "clef level", line: `{"@t":"2026-03-01T12:00:00.1234567Z","@mt":"Charge failed","@l":"Error","@x":"System.InvalidOperationException: declined"}`, format: record.FormatJSON, time: noonMs, level: record.LevelError, message: "Charge failed"},
		{name: "clef rendered message", line: `{"@t":"2026-03-01T12:00:00.1234567Z","@m":"Order 42 placed","@i":"a1b2c3d4"}`, format: record.FormatJSON, time: noonMs, level: record.LevelInfo, message: "Order 42 placed"},
		{name: "clef level of another key is not info", line: `{"@t":"2026-03-01T12:00:00Z","level":"warn","msg":"x"}`, format: record.FormatJSON, time: noon, level: record.LevelWarn, message: "x"},
		{name: "clef unknown level is none, not info", line: `{"@t":"2026-03-01T12:00:00Z","@l":"loud","@m":"x"}`, format: record.FormatJSON, time: noon, message: "x"},
		{name: "clef without time is none", line: `{"@mt":"x"}`, format: record.FormatJSON, message: "x"},
		{name: "clef time is the last time key and still makes the record info", line: `{"@t":"1999-01-01T00:00:00Z","timestamp":"2026-03-01T12:00:00Z","msg":"x"}`, format: record.FormatJSON, time: noon, level: record.LevelInfo, message: "x"},
		{name: "clef level is the last level key", line: `{"@l":"error","log.level":"warn","msg":"x"}`, format: record.FormatJSON, level: record.LevelWarn, message: "x"},
		{name: "event is a message key", line: `{"event": "payment failed", "level": "error", "timestamp": "2026-03-01T12:00:00.123456Z"}`, format: record.FormatJSON, time: noonMs, level: record.LevelError, message: "payment failed"},
		{name: "message keys in order", line: `{"@mt":"t","@m":"m","event":"e","message":"p"}`, format: record.FormatJSON, message: "p"},
		{name: "event before the clef message keys", line: `{"@mt":"t","@m":"m","event":"e"}`, format: record.FormatJSON, message: "e"},
		{name: "rendered message before the template", line: `{"@mt":"t","@m":"m"}`, format: record.FormatJSON, message: "m"},
		{name: "logfmt event is a message key", line: `event=signup user=bob`, format: record.FormatLogfmt, message: "signup"},
		{name: "logfmt clef record without level is info", line: `@t=2026-03-01T12:00:00Z @mt="Order placed"`, format: record.FormatLogfmt, time: noon, level: record.LevelInfo, message: "Order placed"},
		{name: "logfmt clef level and rendered message", line: `@l=warn @m=slow`, format: record.FormatLogfmt, level: record.LevelWarn, message: "slow"},

		{name: "ecs nested log level", line: `{"@timestamp":"2026-03-01T12:00:00.123Z","log":{"level":"ERROR"},"message":"Order 42 failed"}`, format: record.FormatJSON, time: noonMs, level: record.LevelError, message: "Order 42 failed"},
		{name: "docker log string is not a level", line: `{"log":"boot ok","stream":"stdout","time":"2026-03-01T12:00:00.123Z"}`, format: record.FormatJSON, time: noonMs},
		{name: "log string is absent, later level key is used", line: `{"log":"x","@l":"warn","msg":"m"}`, format: record.FormatJSON, level: record.LevelWarn, message: "m"},
		{name: "log object without level is absent, later level key is used", line: `{"log":{"logger":"app"},"@l":"warn","msg":"m"}`, format: record.FormatJSON, level: record.LevelWarn, message: "m"},
		{name: "log object without level leaves a clef record info", line: `{"@t":"2026-03-01T12:00:00Z","log":{"logger":"app"},"msg":"m"}`, format: record.FormatJSON, time: noon, level: record.LevelInfo, message: "m"},
		{name: "log string leaves a clef record info", line: `{"@t":"2026-03-01T12:00:00Z","log":"x","msg":"m"}`, format: record.FormatJSON, time: noon, level: record.LevelInfo, message: "m"},
		{name: "nested level that is not a string is present and none", line: `{"log":{"level":true},"@l":"error","msg":"m"}`, format: record.FormatJSON, message: "m"},
		{name: "nested null level is present and not clef info", line: `{"@t":"2026-03-01T12:00:00Z","log":{"level":null},"msg":"m"}`, format: record.FormatJSON, time: noon, message: "m"},
		{name: "nested unknown level is present and not clef info", line: `{"@t":"2026-03-01T12:00:00Z","log":{"level":"loud"},"msg":"m"}`, format: record.FormatJSON, time: noon, message: "m"},
		{name: "nested level makes a clef record not info", line: `{"@t":"2026-03-01T12:00:00Z","log":{"level":"warn"},"msg":"m"}`, format: record.FormatJSON, time: noon, level: record.LevelWarn, message: "m"},
		{name: "nested level comes before the clef level", line: `{"@l":"warn","log":{"level":"error"},"msg":"m"}`, format: record.FormatJSON, level: record.LevelError, message: "m"},
		{name: "nested level comes after severity", line: `{"log":{"level":"error"},"severity":"warn","msg":"m"}`, format: record.FormatJSON, level: record.LevelWarn, message: "m"},
		{name: "nested level comes after level", line: `{"log":{"level":"error"},"level":"warn","msg":"m"}`, format: record.FormatJSON, level: record.LevelWarn, message: "m"},
		{name: "dotted level key wins over the nested level, before it", line: `{"log.level":"warn","log":{"level":"error"},"msg":"m"}`, format: record.FormatJSON, level: record.LevelWarn, message: "m"},
		{name: "dotted level key wins over the nested level, after it", line: `{"log":{"level":"error"},"log.level":"warn","msg":"m"}`, format: record.FormatJSON, level: record.LevelWarn, message: "m"},
		{name: "unknown dotted level key is present, nested level ignored", line: `{"log.level":"loud","log":{"level":"error"},"msg":"m"}`, format: record.FormatJSON, message: "m"},
		{name: "nested level is read from the log object only", line: `{"other":{"level":"error"},"msg":"m"}`, format: record.FormatJSON, message: "m"},
		{name: "nested level is read one object deep", line: `{"log":{"meta":{"level":"error"}},"msg":"m"}`, format: record.FormatJSON, message: "m"},
		{name: "logfmt log value is not a level", line: `log={"level":"error"} msg=m`, format: record.FormatLogfmt, message: "m"},
		{name: "logfmt dotted level key", line: `log.level=warn msg=m`, format: record.FormatLogfmt, level: record.LevelWarn, message: "m"},
		{name: "winston silly is trace", line: `{"level":"silly","message":"cache probe","timestamp":"2026-03-01T12:00:00.123Z"}`, format: record.FormatJSON, time: noonMs, level: record.LevelTrace, message: "cache probe"},
		{name: "winston http json level is info", line: `{"level":"http","message":"GET /health 200","timestamp":"2026-03-01T12:00:00.123Z"}`, format: record.FormatJSON, time: noonMs, level: record.LevelInfo, message: "GET /health 200"},
		{name: "winston http logfmt level is info", line: `level=HTTP msg="GET /health 200"`, format: record.FormatLogfmt, level: record.LevelInfo, message: "GET /health 200"},
		{name: "http is not a level word in a text line", line: `2026-03-01T12:00:00Z http GET /health`, time: noon, message: "http GET /health"},
		{name: "python json logger keys", line: `{"asctime": "2026-03-01 12:00:00,000", "levelname": "INFO", "name": "orders", "message": "starting"}`, format: record.FormatJSON, time: noon, level: record.LevelInfo, message: "starting"},
		{name: "dotnet json console keys", line: `{"Timestamp":"2026-03-01T12:00:00.000Z","EventId":11,"LogLevel":"Error","Category":"Orders.Api","Message":"charge failed","State":{"Message":"charge failed","{OriginalFormat}":"charge failed"}}`, format: record.FormatJSON, time: noon, level: record.LevelError, message: "charge failed"},
		{name: "dotnet json console level names", line: `{"LogLevel":"Information","Message":"x"}`, format: record.FormatJSON, level: record.LevelInfo, message: "x"},
		{name: "dotnet json console critical", line: `{"LogLevel":"Critical","Message":"x"}`, format: record.FormatJSON, level: record.LevelFatal, message: "x"},
		{name: "dotnet json console trace and warning", line: `{"LogLevel":"Trace","Message":"x"}`, format: record.FormatJSON, level: record.LevelTrace, message: "x"},
		{name: "python and dotnet keys come after the existing keys", line: `{"asctime":"1999-01-01 00:00:00","time":"2026-03-01T12:00:00Z","levelname":"DEBUG","level":"warn","Message":"a","msg":"b"}`, format: record.FormatJSON, time: noon, level: record.LevelWarn, message: "b"},
		{name: "logfmt python keys", line: `asctime="2026-03-01 12:00:00,000" levelname=WARNING message=slow`, format: record.FormatLogfmt, time: noon, level: record.LevelWarn, message: "slow"},
		{name: "crt is fatal in json", line: `{"level":"CRT","msg":"x"}`, format: record.FormatJSON, level: record.LevelFatal, message: "x"},

		{name: "zone offset", line: `{"time":"2026-03-01T14:00:00+02:00","msg":"x"}`, format: record.FormatJSON, time: noon, message: "x"},
		{name: "no zone is utc", line: `{"time":"2026-03-01 12:00:00.250","msg":"x"}`, format: record.FormatJSON, time: "2026-03-01T12:00:00.25Z", message: "x"},
		{name: "comma fraction", line: `time="2026-03-01 12:00:00,123" msg=x`, format: record.FormatLogfmt, time: noonMs, message: "x"},
		{name: "epoch seconds", line: `{"time":1772366400,"msg":"x"}`, format: record.FormatJSON, time: noon, message: "x"},
		{name: "epoch seconds fraction", line: `{"ts":1772366400.5,"msg":"x"}`, format: record.FormatJSON, time: "2026-03-01T12:00:00.5Z", message: "x"},
		{name: "epoch milliseconds", line: `{"ts":1772366400123,"msg":"x"}`, format: record.FormatJSON, time: noonMs, message: "x"},
		{name: "epoch seconds rounded to the nearest millisecond", line: `{"ts":1772366400.1239,"msg":"x"}`, format: record.FormatJSON, time: "2026-03-01T12:00:00.124Z", message: "x"},
		{name: "epoch seconds binary float noise rounds up", line: `{"ts":1772366400.2499998,"msg":"x"}`, format: record.FormatJSON, time: "2026-03-01T12:00:00.25Z", message: "x"},
		{name: "epoch seconds fraction of half a millisecond rounds up", line: `{"ts":1772366400.1235,"msg":"x"}`, format: record.FormatJSON, time: "2026-03-01T12:00:00.124Z", message: "x"},
		{name: "epoch seconds below half a millisecond rounds down", line: `{"ts":1772366400.1234999,"msg":"x"}`, format: record.FormatJSON, time: noonMs, message: "x"},
		{name: "epoch seconds rounding carries into the second", line: `{"ts":1772366399.9996,"msg":"x"}`, format: record.FormatJSON, time: noon, message: "x"},
		{name: "logfmt epoch seconds string rounds", line: `ts=1772366400.2499998 msg=x`, format: record.FormatLogfmt, time: "2026-03-01T12:00:00.25Z", message: "x"},
		{name: "epoch milliseconds truncated not rounded", line: `{"ts":1772366400123.9,"msg":"x"}`, format: record.FormatJSON, time: noonMs, message: "x"},
		{name: "epoch seconds with exponent", line: `{"ts":1.7723664001239e9,"msg":"x"}`, format: record.FormatJSON, time: "2026-03-01T12:00:00.124Z", message: "x"},
		{name: "iso fraction truncated not rounded", line: `{"time":"2026-03-01T12:00:00.1239Z","msg":"x"}`, format: record.FormatJSON, time: noonMs, message: "x"},
		{name: "text fraction truncated not rounded", line: `2026-03-01 12:00:00,9999 ERROR x`, time: "2026-03-01T12:00:00.999Z", level: record.LevelError, message: "x"},
		{name: "unparseable first time key is untimed, later keys ignored", line: `{"time":"yesterday","ts":1772366400,"msg":"x"}`, format: record.FormatJSON, message: "x"},
		{name: "logfmt epoch", line: `ts=1772366400123 msg=x`, format: record.FormatLogfmt, time: noonMs, message: "x"},
		{name: "json string epoch is untimed", line: `{"ts":"1772366400","msg":"x"}`, format: record.FormatJSON, message: "x"},
		{name: "epoch out of range", line: `{"time":1e300,"msg":"x"}`, format: record.FormatJSON, message: "x"},
		{name: "epoch exponent beyond int range", line: `{"ts":1e99999999999999999999,"msg":"x"}`, format: record.FormatJSON, message: "x"},
		{name: "epoch over-long digits", line: `{"ts":1.` + strings.Repeat("0", 80) + `1e9,"msg":"x"}`, format: record.FormatJSON, message: "x"},
		{name: "epoch exponent exact", line: `{"ts":1.7723664048e9,"msg":"x"}`, format: record.FormatJSON, time: "2026-03-01T12:00:04.8Z", message: "x"},
		{name: "epoch milliseconds with exponent", line: `{"ts":1.772366400123e12,"msg":"x"}`, format: record.FormatJSON, time: noonMs, message: "x"},
		{name: "epoch negative exponent", line: `{"ts":17723664001239e-4,"msg":"x"}`, format: record.FormatJSON, time: "2026-03-01T12:00:00.124Z", message: "x"},
		{name: "epoch tiny negative exponent is untimed", line: `{"ts":1e-999999,"msg":"x"}`, format: record.FormatJSON, message: "x"},
		{name: "epoch zero with huge exponent is untimed", line: `{"ts":0e999999,"msg":"x"}`, format: record.FormatJSON, message: "x"},
		{name: "epoch boundary 1e11 is seconds", line: `{"ts":100000000000,"msg":"x"}`, format: record.FormatJSON, time: "5138-11-16T09:46:40Z", message: "x"},
		{name: "epoch just above 1e11 is milliseconds and before 2000", line: `{"ts":100000000001,"msg":"x"}`, format: record.FormatJSON, message: "x"},
		{name: "epoch max milliseconds", line: `{"ts":253402300799999,"msg":"x"}`, format: record.FormatJSON, time: "9999-12-31T23:59:59.999Z", message: "x"},
		{name: "epoch past max milliseconds", line: `{"ts":253402300800000,"msg":"x"}`, format: record.FormatJSON, message: "x"},
		{name: "epoch zero is untimed", line: `{"time":0,"level":"error","msg":"x"}`, format: record.FormatJSON, level: record.LevelError, message: "x"},
		{name: "epoch seconds at 2000-01-01", line: `{"ts":946684800,"msg":"x"}`, format: record.FormatJSON, time: "2000-01-01T00:00:00Z", message: "x"},
		{name: "epoch seconds just before 2000-01-01", line: `{"ts":946684799,"msg":"x"}`, format: record.FormatJSON, message: "x"},
		{name: "epoch milliseconds just before 2000-01-01", line: `{"ts":946684799999,"msg":"x"}`, format: record.FormatJSON, message: "x"},
		{name: "iso before 2000 is untimed", line: `{"time":"1999-12-31T23:59:59.999Z","msg":"x"}`, format: record.FormatJSON, message: "x"},
		{name: "iso past max is untimed", line: `{"time":"9999-12-31T23:59:59-02:00","msg":"x"}`, format: record.FormatJSON, message: "x"},
		{name: "slash date", line: `{"time":"2026/03/01 12:00:00","msg":"x"}`, format: record.FormatJSON, time: noon, message: "x"},
		{name: "offset after a space", line: `{"time":"2026-03-01 13:00:00 +0100","msg":"x"}`, format: record.FormatJSON, time: noon, message: "x"},
		{name: "offset with colon after a space", line: `{"time":"2026-03-01T07:00:00.5 -05:00","msg":"x"}`, format: record.FormatJSON, time: "2026-03-01T12:00:00.5Z", message: "x"},
		{name: "hour-only offset after a space is untimed", line: `{"time":"2026-03-01 12:00:00 +01","msg":"x"}`, format: record.FormatJSON, message: "x"},
		{name: "trailing UTC", line: `{"time":"2026-03-01 12:00:00 UTC","msg":"x"}`, format: record.FormatJSON, time: noon, message: "x"},
		{name: "trailing GMT after an offset", line: `time="2026-03-01T13:00:00+01:00 GMT" msg=x`, format: record.FormatLogfmt, time: noon, message: "x"},
		{name: "clock alone is untimed", line: `{"time":"12:00:00","msg":"x"}`, format: record.FormatJSON, message: "x"},
		{name: "date alone is untimed", line: `{"time":"2026-03-01","msg":"x"}`, format: record.FormatJSON, message: "x"},
		{name: "unsupported date-time separator is untimed", line: `{"time":"2026-03-01_12:00:00","msg":"x"}`, format: record.FormatJSON, message: "x"},

		{name: "text space and comma fraction with bracketed token", line: `2026-03-01 12:00:00,123 [main] WARN retry 3`, time: noonMs, level: record.LevelWarn, message: "retry 3"},
		{name: "text offset", line: `2026-03-01T14:00:00+0200 info started`, time: noon, level: record.LevelInfo, message: "started"},
		{name: "text timestamp at 2000-01-01", line: `2000-01-01T00:00:00Z ERROR x`, time: "2000-01-01T00:00:00Z", level: record.LevelError, message: "x"},
		{name: "out-of-range stamp still stamps the line for alias matching", line: `1970-01-01 00:00:05 alert x`, level: record.LevelFatal, message: "x"},
		{name: "text untimed canonical name in title case", line: `Error response from daemon`, level: record.LevelError, message: "response from daemon"},
		{name: "text untimed upper case alias", line: `WARNING disk low`, level: record.LevelWarn, message: "disk low"},
		{name: "text untimed title case alias is a word", line: `Alert sent to ops`, message: "Alert sent to ops"},
		{name: "text untimed alias with colon matches any case", line: `Alert: sent to ops`, level: record.LevelFatal, message: "sent to ops"},
		{name: "text untimed bracketed alias matches any case", line: `[Notice] board updated`, level: record.LevelInfo, message: "board updated"},
		{name: "text untimed bare alias after bracketed token", line: `[main] Alert sent`, message: "[main] Alert sent"},
		{name: "text timed alias matches any case", line: `2026-03-01T12:00:00Z alert sent to ops`, time: noon, level: record.LevelFatal, message: "sent to ops"},
		{name: "text bracketed level", line: `[ERROR] disk full`, level: record.LevelError, message: "disk full"},
		{name: "text level with colon", line: `error: disk full`, level: record.LevelError, message: "disk full"},
		{name: "text level only after bracketed token", line: `2026-03-01T12:00:00Z starting [WARN] x`, time: noon, message: "starting [WARN] x"},
		{name: "text invalid date", line: `2026-13-01 12:00:00 ERROR x`, message: "2026-13-01 12:00:00 ERROR x"},
		{name: "text timestamp glued to word", line: `2026-03-01T12:00:00Zoops ERROR x`, message: "2026-03-01T12:00:00Zoops ERROR x"},
		{name: "indented logfmt line is text", line: "  level=error msg=x", message: "level=error msg=x"},

		{name: "malformed json falls through to text", line: `{"level":"error","msg":"x"`, message: wholeLine},
		{name: "json with trailing data falls through", line: `{"level":"error"} tail`, message: wholeLine},
		{name: "malformed json falls through to logfmt", line: `{a=1 msg=hello`, format: record.FormatLogfmt, message: "hello"},
		{name: "json array is not a record", line: `[1,2]`, message: "[1,2]"},
		{name: "logfmt without level or message key", line: `a=1 b=2`, message: "a=1 b=2"},
		{name: "logfmt with a bare word", line: `msg=x extra`, message: "msg=x extra"},
		{name: "logfmt with unterminated quote", line: `msg="x level=error`, message: wholeLine},
	}
	runParseCases(t, testcases)
}

func TestParseTextHeader(t *testing.T) {
	testcases := []parseCase{
		// Leads before a stamp
		{name: "lead group is dropped and the separator after the level too", line: `[12-3] 2026-03-01T13:00:00.000+01:00 INFO - [Indexer] built index`, time: noon, level: record.LevelInfo, message: "[Indexer] built index"},
		{name: "lead group without a level", line: `[12-3] 2026-03-01T12:00:00Z indexing done`, time: noon, message: "indexing done"},
		{name: "lead groups of both bracket kinds", line: `[pod/api-7f9c/app] (worker-2) 2026-03-01T12:00:00Z WARN slow`, time: noon, level: record.LevelWarn, message: "slow"},
		{name: "lead word and separator", line: `api-1 | 2026-03-01T12:00:00Z ERROR boom`, time: noon, level: record.LevelError, message: "boom"},
		{name: "lead angle group", line: `<11> 2026-03-01T12:00:00Z ERROR boom`, time: noon, level: record.LevelError, message: "boom"},
		{name: "lead level in a group", line: `[ERROR] 2026-03-01 12:00:00 disk full`, time: noon, level: record.LevelError, message: "disk full"},
		{name: "lead bare level and separator after the stamp", line: `ERROR 2026-03-01 12:00:00 - disk full`, time: noon, level: record.LevelError, message: "disk full"},
		{name: "lead level wins over the level in the stamp group", line: `WARN [2026-03-01 12:00:00 ERR] disk full`, time: noon, level: record.LevelWarn, message: "disk full"},
		{name: "lead fillers and a level without a stamp", line: `[12-3] INFO - [Indexer] built`, level: record.LevelInfo, message: "[Indexer] built"},
		{name: "filler pair that is not a level keeps the message after the stamp", line: `[12-3] 2026-03-01T12:00:00.000+00:00 PRINT - [Cli] hello`, time: noon, message: "PRINT - [Cli] hello"},
		{name: "three lead units are not a lead", line: `[a] [b] [c] 2026-03-01T12:00:00Z ERROR x`, message: wholeLine},
		{name: "lead group of 64 bytes is a filler", line: `[` + strings.Repeat("a", 62) + `] 2026-03-01T12:00:00Z ERROR x`, time: noon, level: record.LevelError, message: "x"},
		{name: "lead group over 64 bytes is not a group", line: `[` + strings.Repeat("a", 63) + `] 2026-03-01T12:00:00Z ERROR x`, message: wholeLine},
		{name: "first lead level wins", line: `WARN ERROR 2026-03-01T12:00:00Z x`, time: noon, level: record.LevelWarn, message: "x"},
		{name: "stamp after other words is not a stamp", line: `Deadline 2026-03-01T12:00:00Z passed`, message: wholeLine},
		{name: "group name without a stamp or level", line: `[NODE-TANTIVY] indexing started`, message: wholeLine},

		// Stamp shapes
		{name: "slash date with a level group", line: `2026/03/01 12:00:00 [error] 31#31: *1 connect() failed`, time: noon, level: record.LevelError, message: "31#31: *1 connect() failed"},
		{name: "offset after a space", line: `2026-03-01 13:00:00.123 +01:00 [ERR] payment failed`, time: noonMs, level: record.LevelError, message: "payment failed"},
		{name: "trailing UTC then a filler group and a colon level", line: `2026-03-01 12:00:00.123 UTC [4242] ERROR:  relation missing`, time: noonMs, level: record.LevelError, message: "relation missing"},
		{name: "stamp group then a bare level", line: `[2026-03-01 12:00:00,123] ERROR in app: Exception on /orders [GET]`, time: noonMs, level: record.LevelError, message: "in app: Exception on /orders [GET]"},
		{name: "stamp group with an offset and level group", line: `[2026-03-01 12:00:00 +0000] [4242] [ERROR] Worker timeout`, time: noon, level: record.LevelError, message: "Worker timeout"},
		{name: "clock then a filler group", line: `12:00:00.123 [main] WARN c.e.Demo - slow`, level: record.LevelWarn, message: "slow"},
		{name: "clock group then a level with a glued group", line: `[12:00:00.123] INFO (4242): listening`, level: record.LevelInfo, message: "(4242): listening"},
		{name: "clock and level in one group", line: `[12:00:00 ERR] Payment failed`, level: record.LevelError, message: "Payment failed"},
		{name: "invalid clock is not a stamp", line: `25:00:00 ERROR x`, message: wholeLine},
		{name: "hour-only offset after a space is not part of the stamp", line: `2026-03-01 12:00:00 +01 ERROR x`, time: noon, message: "+01 ERROR x"},
		{name: "year 1 is a stamp without a time", line: `0001-01-01T00:00:00Z alert x`, level: record.LevelFatal, message: "x"},
		{name: "fraction of 18 digits is a stamp", line: `2026-03-01T12:00:00.123456789012345678 ERROR x`, time: noonMs, level: record.LevelError, message: "x"},
		{name: "fraction over 18 digits is not a stamp", line: `2026-03-01T12:00:00.1234567890123456789 ERROR x`, message: wholeLine},
		{name: "clock fraction over 18 digits is not a stamp", line: `12:00:00.1234567890123456789 ERROR x`, message: wholeLine},
		{name: "stamp group level is separated by a space", line: "[2026-03-01 12:00:00\tERR] y", message: wholeLine},
		{name: "message has no leading whitespace after a stamp", line: "00:00:00 \f0", message: "0"},

		// Fillers and level shapes
		{name: "separator-delimited fillers", line: `2026-03-01 12:00:00,123 - orders - ERROR - payment failed`, time: noonMs, level: record.LevelError, message: "payment failed"},
		{name: "pipe-delimited fillers keep a later separator", line: `2026-03-01 12:00:00.123 | WARNING  | app.db:connect:42 - slow pool`, time: noonMs, level: record.LevelWarn, message: "app.db:connect:42 - slow pool"},
		{name: "two group fillers before an unstamped level", line: `[main] [req-7] WARN retry`, level: record.LevelWarn, message: "retry"},
		{name: "four group fillers before a level", line: `[a] [b] [c] [d] WARN retry`, message: wholeLine},
		{name: "channel before a colon level on a stamped line", line: `[2026-03-01T12:00:00.000000+00:00] production.ERROR: payment failed {"order":42} []`, time: noon, level: record.LevelError, message: `payment failed {"order":42} []`},
		{name: "channel is ignored without a stamp", line: `java.lang.Error: boom`, message: wholeLine},
		{name: "level group with surrounding spaces", line: `[ INFO ] ready`, level: record.LevelInfo, message: "ready"},
		{name: "level in an angle group", line: `<warn> low disk`, level: record.LevelWarn, message: "low disk"},
		{name: "colon level with glued message", line: `WARNING:root:disk low`, level: record.LevelWarn, message: "disk low"},
		{name: "level group followed by a colon", line: `[ERROR]: disk full`, level: record.LevelError, message: "disk full"},
		{name: "level between spaces after a stamp", line: `2026-03-01T12:00:00.123+01:00  INFO 4242 --- [main] c.e.Demo : Started`, time: "2026-03-01T11:00:00.123Z", level: record.LevelInfo, message: "Started"},
		{name: "angle bracket separator after the level is dropped", line: `WARN > disk 91%`, level: record.LevelWarn, message: "disk 91%"},
		{name: "signed number after the level is not a separator", line: `WARN -1 credits`, level: record.LevelWarn, message: "-1 credits"},
		{name: "four-character dashes are not a separator", line: `WARN ---- x`, level: record.LevelWarn, message: "---- x"},

		// Level names that are levels only before a colon
		{name: "print before a colon is not a level", line: `print: ready`, message: wholeLine},
		{name: "config before a colon is info", line: `CONFIG: pool size 10`, level: record.LevelInfo, message: "pool size 10"},
		{name: "severe before a colon is error", line: `SEVERE: payment failed`, level: record.LevelError, message: "payment failed"},
		{name: "finer and finest before a colon are trace", line: `FINEST: probe`, level: record.LevelTrace, message: "probe"},
		{name: "crt is fatal in a bare, group and colon form", line: `2026-03-01T12:00:00Z CRT boom`, time: noon, level: record.LevelFatal, message: "boom"},
		{name: "crt in a group is fatal", line: `[CRT] boom`, level: record.LevelFatal, message: "boom"},
		{name: "crt before a colon is fatal", line: `crt: boom`, level: record.LevelFatal, message: "boom"},
		{name: "crt with a clock and a group", line: `[12:00:00 CRT] boom`, level: record.LevelFatal, message: "boom"},
		{name: "fine in a group is not a level", line: `[FINE] ready`, message: wholeLine},
		{name: "fine without a colon is not a level", line: `FINE ready`, message: wholeLine},

		// Winston http, a level in a text line only as a lowercase prefix
		{name: "http prefix is info", line: `http: request completed {"status":200}`, level: record.LevelInfo, message: `request completed {"status":200}`},
		{name: "http url is not a level", line: `http://x/y`, message: wholeLine},
		{name: "http status line is not a level", line: `HTTP/1.1 200 OK`, message: wholeLine},
		{name: "http in upper case is not a level prefix", line: `HTTP: docs moved`, message: wholeLine},
		{name: "http mid-line is not a level", line: `see http: docs`, message: wholeLine},
		{name: "http after a stamp is not a level", line: `2026-03-01T12:00:00Z http: docs`, time: noon, message: "http: docs"},
		{name: "http without a space after the colon is not a level", line: `http:docs`, message: wholeLine},

		// sd-daemon priority prefix
		{name: "sd prefix 0 is fatal", line: `<0>kernel panic`, level: record.LevelFatal, message: "kernel panic"},
		{name: "sd prefix 2 is fatal", line: `<2>disk gone`, level: record.LevelFatal, message: "disk gone"},
		{name: "sd prefix 3 is error", line: `<3>payment failed`, level: record.LevelError, message: "payment failed"},
		{name: "sd prefix 4 is warn", line: `<4>slow`, level: record.LevelWarn, message: "slow"},
		{name: "sd prefix 5 is info", line: `<5>notice`, level: record.LevelInfo, message: "notice"},
		{name: "sd prefix 6 is info", line: `<6>Microsoft.Hosting.Lifetime[14] Now listening on: http://127.0.0.1:8080`, level: record.LevelInfo, message: "Microsoft.Hosting.Lifetime[14] Now listening on: http://127.0.0.1:8080"},
		{name: "sd prefix 7 is debug", line: `<7>probe`, level: record.LevelDebug, message: "probe"},
		{name: "html tag is not a priority", line: `<html>`, message: wholeLine},
		{name: "html tag with text is not a priority", line: `<html>x`, message: wholeLine},
		{name: "two digit priority is not an sd prefix", line: `<10>x`, message: wholeLine},
		{name: "priority 8 is not an sd prefix", line: `<8>x`, message: wholeLine},
		{name: "sd prefix without text is not a prefix", line: `<3>`, message: wholeLine},
		{name: "sd prefix followed by a blank is a lead group", line: `<3> x`, message: wholeLine},
		{name: "sd prefix is not read in an indented line", line: `  <3>x`, message: "<3>x"},

		// Java util logging
		{name: "jul stamp pm", line: `Mar 01, 2026 12:00:00 PM orders.Story start`, time: noon, message: "orders.Story start"},
		{name: "jul stamp am midnight", line: `Mar 01, 2026 12:00:00 AM orders.Story start`, time: "2026-03-01T00:00:00Z", message: "orders.Story start"},
		{name: "jul stamp pm afternoon", line: `Mar 01, 2026 2:05:09 PM orders.Story start`, time: "2026-03-01T14:05:09Z", message: "orders.Story start"},
		{name: "jul stamp single digit day", line: `Mar 1, 2026 9:30:00 AM orders.Story start`, time: "2026-03-01T09:30:00Z", message: "orders.Story start"},
		{name: "jul stamp ends the line", line: `Mar 01, 2026 12:00:00 PM`, time: noon, message: ""},
		{name: "jul stamp with unknown month is not a stamp", line: `Foo 01, 2026 12:00:00 PM x`, message: wholeLine},
		{name: "jul stamp without a meridiem is not a stamp", line: `Mar 01, 2026 12:00:00 x`, message: wholeLine},
		{name: "jul stamp with hour 13 pm is not a stamp", line: `Mar 01, 2026 13:00:00 PM x`, message: wholeLine},
		{name: "jul stamp glued to a word is not a stamp", line: `Mar 01, 2026 12:00:00 PMx`, message: wholeLine},
		{name: "month word prose is not a stamp", line: `Mar 01 deploy finished`, message: wholeLine},
		{name: "jul level line", line: `INFO: starting orders v1.4.2`, level: record.LevelInfo, message: "starting orders v1.4.2"},
		{name: "jul warning line", line: `WARNING: pool nearly full`, level: record.LevelWarn, message: "pool nearly full"},

		// Glued pipe separators
		{name: "glued pipes between stamp, level and logger", line: `2026-03-01T12:00:00.000Z|WARN|orders.payments|payment provider timeout`, time: "2026-03-01T12:00:00Z", level: record.LevelWarn, message: "orders.payments|payment provider timeout"},
		{name: "glued pipe after the stamp only", line: `2026-03-01T12:00:00Z|ERROR boom`, time: noon, level: record.LevelError, message: "boom"},
		{name: "glued pipe after the level only", line: `2026-03-01T12:00:00Z WARN|orders|slow`, time: noon, level: record.LevelWarn, message: "orders|slow"},
		{name: "glued pipe before a colon in the message", line: `2026-03-01T12:00:00Z|WARN|orders|payment: failed`, time: noon, level: record.LevelWarn, message: "orders|payment: failed"},
		{name: "glued pipe with a clock", line: `12:00:00.123|INFO|orders|started`, level: record.LevelInfo, message: "orders|started"},
		{name: "glued pipe with a word that is not a level", line: `2026-03-01T12:00:00Z|api|WARN|x`, time: noon, message: "api|WARN|x"},
		{name: "glued pipe is not read without a stamp", line: `WARN|orders|slow`, message: wholeLine},
		{name: "glued pipe table row without a stamp is not a level", line: `Error|3|x`, message: wholeLine},

		// Prefixes of the header that split groups
		{name: "spring boot 3 with application name", line: `2026-03-01T12:00:04.750Z ERROR 1 --- [orders] [nio-8080-exec-6] orders.payments                          : payment failed for card ...`, time: "2026-03-01T12:00:04.75Z", level: record.LevelError, message: "payment failed for card ..."},
		{name: "spring boot 2 without application name", line: `2026-03-01 12:00:00.123  WARN 4242 --- [           main] c.e.s.Shop                   : slow start`, time: noonMs, level: record.LevelWarn, message: "slow start"},
		{name: "spring boot message with a colon keeps everything after the first marker colon", line: `2026-03-01 12:00:00.123 ERROR 7 --- [main] c.e.Shop : failed : retry`, time: noonMs, level: record.LevelError, message: "failed : retry"},
		{name: "spring boot header without the marker keeps the message", line: `2026-03-01 12:00:00.123 ERROR 7 [main] c.e.Shop : failed`, time: noonMs, level: record.LevelError, message: "7 [main] c.e.Shop : failed"},
		{name: "spring boot header with a word instead of a pid keeps the message", line: `2026-03-01 12:00:00.123 ERROR retry --- [main] c.e.Shop : failed`, time: noonMs, level: record.LevelError, message: "retry --- [main] c.e.Shop : failed"},
		{name: "spring boot header without a thread keeps the message", line: `2026-03-01 12:00:00.123 ERROR 7 --- c.e.Shop : failed`, time: noonMs, level: record.LevelError, message: "7 --- c.e.Shop : failed"},
		{name: "spring boot header without a logger colon keeps the message", line: `2026-03-01 12:00:00.123 ERROR 7 --- [main] failed to start`, time: noonMs, level: record.LevelError, message: "7 --- [main] failed to start"},
		{name: "spring boot header with three groups keeps the message", line: `2026-03-01 12:00:00.123 ERROR 7 --- [a] [b] [c] c.e.Shop : failed`, time: noonMs, level: record.LevelError, message: "7 --- [a] [b] [c] c.e.Shop : failed"},
		{name: "log4j2 thread then logger with a dash", line: `2026-03-01 12:00:00.250 DEBUG [main] o.app - config loaded: env=production`, time: "2026-03-01T12:00:00.25Z", level: record.LevelDebug, message: "config loaded: env=production"},
		{name: "logger with dollar and dots and a double dash", line: `2026-03-01 12:00:00.250 INFO [pool-1-thread-3] com.x.Outer$Inner -- done`, time: "2026-03-01T12:00:00.25Z", level: record.LevelInfo, message: "done"},
		{name: "logback thread before the level with a double dash", line: `12:00:00.123 [main] INFO  com.x.Y -- Started`, level: record.LevelInfo, message: "Started"},
		{name: "logback thread before the level with a dash", line: `12:00:00.123 [main] WARN com.x.Y - slow`, level: record.LevelWarn, message: "slow"},
		{name: "logger without a dash separator keeps the message", line: `2026-03-01 12:00:00.250 INFO [main] o.app started`, time: "2026-03-01T12:00:00.25Z", level: record.LevelInfo, message: "[main] o.app started"},
		{name: "logger with other characters keeps the message", line: `2026-03-01 12:00:00.250 INFO [main] load config.yaml - ok`, time: "2026-03-01T12:00:00.25Z", level: record.LevelInfo, message: "[main] load config.yaml - ok"},
		{name: "logger and dash without a thread keep the message", line: `WARN retry - 3 left`, level: record.LevelWarn, message: "retry - 3 left"},
		{name: "logger and dash after a stamp without a thread keep the message", line: `2026-03-01 12:00:00,123 WARN orders - slow`, time: noonMs, level: record.LevelWarn, message: "orders - slow"},
		{name: "logger with three dashes keeps the message", line: `2026-03-01 12:00:00.250 INFO [main] o.app --- x`, time: "2026-03-01T12:00:00.25Z", level: record.LevelInfo, message: "[main] o.app --- x"},
		{name: "level group is not a thread", line: `2026-03-01 12:00:00 [ERROR] orders - payment failed`, time: noon, level: record.LevelError, message: "orders - payment failed"},
		{name: "python glued level and logger", line: `INFO:orders.http:GET /health 200`, level: record.LevelInfo, message: "GET /health 200"},
		{name: "python glued error on root", line: `ERROR:root:boom`, level: record.LevelError, message: "boom"},
		{name: "python glued message keeps later colons", line: `WARNING:orders:disk: 91% full`, level: record.LevelWarn, message: "disk: 91% full"},
		{name: "python glued form without a message", line: `ERROR:root:`, level: record.LevelError, message: ""},
		{name: "spaced level colon keeps the message", line: `ERROR: database: connection lost`, level: record.LevelError, message: "database: connection lost"},
		{name: "glued level without a logger colon keeps the message", line: `ERROR:boom`, level: record.LevelError, message: "boom"},
		{name: "glued name with spaces is not a logger", line: `ERROR:db unreachable: retry`, level: record.LevelError, message: "db unreachable: retry"},
		{name: "glued url is not a logger", line: `ERROR:http://x/y failed`, level: record.LevelError, message: "http://x/y failed"},
		{name: "colon in a message without the marker is kept", line: `2026-03-01 12:00:00 INFO job : done`, time: noon, level: record.LevelInfo, message: "job : done"},

		// .NET console level names, which are levels only before a colon
		{name: "fail before a colon is error", line: `fail: Shop.Api.OrdersController[0] Order 42 failed`, level: record.LevelError, message: "Shop.Api.OrdersController[0] Order 42 failed"},
		{name: "dbug before a colon is debug", line: `dbug: Microsoft.EntityFrameworkCore.Infrastructure[10403]`, level: record.LevelDebug, message: "Microsoft.EntityFrameworkCore.Infrastructure[10403]"},
		{name: "trce before a colon is trace", line: `trce: Shop.Api.Cache[7]`, level: record.LevelTrace, message: "Shop.Api.Cache[7]"},
		{name: "fail before a colon is matched in any case", line: `FAIL: Shop.Api.Orders[0] Order 42 failed`, level: record.LevelError, message: "Shop.Api.Orders[0] Order 42 failed"},
		{name: "short name after a stamp", line: `2026-03-01 12:00:00.123 fail: Shop.Api.Worker[9] worker stopped`, time: noonMs, level: record.LevelError, message: "Shop.Api.Worker[9] worker stopped"},
		{name: "short name after a clock", line: `12:00:00 dbug: Shop.Api.Cache[3] cache cold`, level: record.LevelDebug, message: "Shop.Api.Cache[3] cache cold"},
		{name: "short name in a lead before a stamp", line: `trce: 2026-03-01T12:00:00Z x`, time: noon, level: record.LevelTrace, message: "x"},
		{name: "short name in a group is not a level", line: `[fail] disk full`, message: wholeLine},
		{name: "short name in a stamp group is not a level", line: `[12:00:00 dbug] disk full`, message: wholeLine},
		{name: "bare short name is not a level", line: `fail disk full`, message: wholeLine},
		{name: "bare upper case short name is not a level", line: `TRCE disk full`, message: wholeLine},
		{name: "short name without a colon after a stamp is not a level", line: `2026-03-01T12:00:00Z dbug disk full`, time: noon, message: "dbug disk full"},
		{name: "short name as a message word", line: `2026-03-01T12:00:00Z ERROR payment fail: retry`, time: noon, level: record.LevelError, message: "payment fail: retry"},
		{name: "short name after a word is not a level", line: `2026-03-01T12:00:00Z user fail: x`, time: noon, message: "user fail: x"},
		{name: "fine before a colon is debug", line: `FINE: ready`, level: record.LevelDebug, message: "ready"},

		// Words that look like levels
		{name: "untimed upper case word that is not an alias", line: `FAIL src/cart.test.ts`, message: wholeLine},
		{name: "separator before a level word is not a lead without a stamp", line: `- Error handling improved`, message: wholeLine},
		{name: "table row is not a level", line: `| Error | 3 |`, message: wholeLine},
		{name: "level word is not the token after the stamp", line: `2026-03-01T12:00:00Z user error count 3`, time: noon, message: "user error count 3"},
	}
	runParseCases(t, testcases)
}

func TestParseTimestampPrefix(t *testing.T) {
	testcases := []parseCase{
		// Payload parsed
		{name: "json after a nanosecond stamp", line: `2026-03-01T12:00:00.123456789Z {"level":"error","msg":"db timeout"}`, format: record.FormatJSON, time: noonMs, level: record.LevelError, message: "db timeout"},
		{name: "json after a stdout tag", line: `2026-03-01T12:00:00.123456789Z stdout F {"level":"info","msg":"ready"}`, format: record.FormatJSON, time: noonMs, level: record.LevelInfo, message: "ready"},
		{name: "logfmt after a stderr tag", line: `2026-03-01T12:00:00Z stderr F level=error msg="boom"`, format: record.FormatLogfmt, time: noon, level: record.LevelError, message: "boom"},
		{name: "logfmt with a message key only", line: `2026-03-01T12:00:00Z msg=hello`, format: record.FormatLogfmt, time: noon, message: "hello"},
		{name: "logfmt after a lead word", line: `api-1 | 2026-03-01T12:00:00Z level=warn msg="cache cold"`, format: record.FormatLogfmt, time: noon, level: record.LevelWarn, message: "cache cold"},
		{name: "malformed json falls through to logfmt", line: `2026-03-01T12:00:00Z {a=1 msg=hello`, format: record.FormatLogfmt, time: noon, message: "hello"},
		{name: "json after a stamp group", line: `[2026-03-01 12:00:00] {"msg":"x"}`, format: record.FormatJSON, time: noon, message: "x"},

		// Time from the payload or the stamp
		{name: "payload time wins in json", line: `2026-03-01T12:00:05Z {"time":"2026-03-01T12:00:00Z","msg":"slow"}`, format: record.FormatJSON, time: noon, message: "slow"},
		{name: "payload time wins in logfmt", line: `2026-03-01T12:00:05Z ts=2026-03-01T12:00:00Z level=warn msg=slow`, format: record.FormatLogfmt, time: noon, level: record.LevelWarn, message: "slow"},
		{name: "stamp time when the payload time is out of range", line: `2026-03-01T12:00:05Z {"time":0,"msg":"x"}`, format: record.FormatJSON, time: "2026-03-01T12:00:05Z", message: "x"},
		{name: "clock stamp gives no time", line: `12:00:00.123 {"level":"info","msg":"x"}`, format: record.FormatJSON, level: record.LevelInfo, message: "x"},
		{name: "out-of-range stamp gives no time", line: `1970-01-01T00:00:05Z {"msg":"x"}`, format: record.FormatJSON, message: "x"},

		// Lines that stay text
		{name: "partial line tag", line: `2026-03-01T12:00:00Z stdout P {"level":"info","msg":"par`, time: noon, message: `stdout P {"level":"info","msg":"par`},
		{name: "stream tag before plain text", line: `2026-03-01T12:00:00Z stdout F starting`, time: noon, message: "stdout F starting"},
		{name: "text after the json object", line: `2026-03-01T12:00:00Z {"msg":"x"} done`, time: noon, message: `{"msg":"x"} done`},
		{name: "words before the json object", line: `2026-03-01T12:00:00Z got {"msg":"x"}`, time: noon, message: `got {"msg":"x"}`},
		{name: "logfmt without a level or message key", line: `2026-03-01T12:00:00Z user=bob action=login`, time: noon, message: "user=bob action=login"},
		{name: "logfmt with a bare word in the message", line: `2026-03-01T12:00:00Z msg=hello world`, time: noon, message: "msg=hello world"},
		{name: "level after the stamp", line: `2026-03-01T12:00:00Z ERROR {"msg":"x"}`, time: noon, level: record.LevelError, message: `{"msg":"x"}`},
		{name: "level in the lead", line: `[ERROR] 2026-03-01T12:00:00Z {"msg":"x"}`, time: noon, level: record.LevelError, message: `{"msg":"x"}`},
		{name: "second stamp is not a prefix", line: `2026-03-01T12:00:00Z 2026-03-01T12:00:01Z {"msg":"x"}`, time: noon, message: `2026-03-01T12:00:01Z {"msg":"x"}`},
		{name: "json without a stamp", line: `Deadline: {"msg":"x"}`, message: wholeLine},
		{name: "indented line is not a prefixed payload", line: `  2026-03-01T12:00:00Z {"msg":"x"}`, time: noon, message: `{"msg":"x"}`},
		{name: "blank before a logfmt payload", line: "2026-03-01T12:00:00Z stdout F  msg=x", time: noon, message: "stdout F  msg=x"},
	}
	runParseCases(t, testcases)
}

func TestParseCommonStacks(t *testing.T) {
	testcases := []parseCase{
		// Node.js
		{name: "pino with an err object", line: `{"level":50,"time":1772366400123,"pid":7,"hostname":"web-1","err":{"type":"Error"},"msg":"charge failed"}`, format: record.FormatJSON, time: noonMs, level: record.LevelError, message: "charge failed"},
		{name: "winston info", line: `{"level":"info","message":"listening","timestamp":"2026-03-01T12:00:00.123Z"}`, format: record.FormatJSON, time: noonMs, level: record.LevelInfo, message: "listening"},
		{name: "winston http", line: `{"level":"http","message":"GET /health 200","timestamp":"2026-03-01T12:00:00.123Z"}`, format: record.FormatJSON, time: noonMs, level: record.LevelInfo, message: "GET /health 200"},
		{name: "node error line", line: `Error: boom`, level: record.LevelError, message: "boom"},
		{name: "node crash source location", line: `/app/src/server.js:42`, message: wholeLine},
		{name: "node crash trailer", line: `Node.js v22.12.0`, message: wholeLine},

		// .NET
		{name: "console info category", line: `info: Microsoft.Hosting.Lifetime[14]`, level: record.LevelInfo, message: "Microsoft.Hosting.Lifetime[14]"},
		{name: "console crit after a stamp", line: `2026-03-01 12:00:00.123 crit: Shop.Api.Worker[9] worker stopped`, time: noonMs, level: record.LevelFatal, message: "Shop.Api.Worker[9] worker stopped"},
		{name: "console warn after a clock", line: `12:00:00 warn: Shop.Api.Cache[3] cache cold`, level: record.LevelWarn, message: "Shop.Api.Cache[3] cache cold"},

		// Python
		{name: "logging basicConfig", line: `ERROR:shop.orders:payment failed`, level: record.LevelError, message: "payment failed"},
		{name: "traceback header is not a level", line: `Traceback (most recent call last):`, message: wholeLine},
		{name: "exception line alone is not a level", line: `ValueError: invalid literal for int() with base 10: 'x'`, message: wholeLine},
		{name: "structlog console", line: `2026-03-01 12:00:00 [error    ] payment failed   order_id=42`, time: noon, level: record.LevelError, message: "payment failed   order_id=42"},
		{name: "uvicorn access line", line: `INFO:     127.0.0.1:54321 - "GET /orders HTTP/1.1" 200 OK`, level: record.LevelInfo, message: `127.0.0.1:54321 - "GET /orders HTTP/1.1" 200 OK`},
		{name: "gunicorn", line: `[2026-03-01 12:00:00 +0000] [42] [INFO] Booting worker with pid: 42`, time: noon, level: record.LevelInfo, message: "Booting worker with pid: 42"},

		// Java
		{name: "spring boot 3 info", line: `2026-03-01T12:00:00.123Z  INFO 4242 --- [shop] [           main] c.e.s.ShopApplication                    : Started ShopApplication in 2.1 seconds`, time: noonMs, level: record.LevelInfo, message: "Started ShopApplication in 2.1 seconds"},
		{name: "spring boot error", line: `2026-03-01 12:00:00.123 ERROR 4242 --- [nio-8080-exec-1] c.e.s.OrderController                    : Order 42 failed`, time: noonMs, level: record.LevelError, message: "Order 42 failed"},
		{name: "logback default pattern", line: `12:00:00.123 [main] INFO c.e.s.ShopApplication -- Started`, level: record.LevelInfo, message: "Started"},
		{name: "caused by line alone is not a level", line: `Caused by: java.net.SocketTimeoutException: Read timed out`, message: wholeLine},
		{name: "logstash encoder", line: `{"@timestamp":"2026-03-01T13:00:00.123+01:00","@version":"1","message":"Started","logger_name":"c.e.s.ShopApplication","thread_name":"main","level":"INFO","level_value":20000}`, format: record.FormatJSON, time: noonMs, level: record.LevelInfo, message: "Started"},
	}
	runParseCases(t, testcases)
}

func runParseCases(t *testing.T, testcases []parseCase) {
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			assertParse(t, tc)
		})
	}
}

func assertParse(t *testing.T, want parseCase) {
	t.Helper()
	got := record.Parse(want.line)
	var gotTime string
	if !got.Time.IsZero() {
		gotTime = got.Time.Format(time.RFC3339Nano)
	}
	wantMessage := want.message
	if wantMessage == wholeLine {
		wantMessage = want.line
	}
	if got.Format != want.format {
		t.Errorf("Parse(%q).Format = %v, want %v", want.line, got.Format, want.format)
	}
	if gotTime != want.time {
		t.Errorf("Parse(%q).Time = %q, want %q", want.line, gotTime, want.time)
	}
	if got.Level != want.level {
		t.Errorf("Parse(%q).Level = %v, want %v", want.line, got.Level, want.level)
	}
	if got.Message != wantMessage {
		t.Errorf("Parse(%q).Message = %q, want %q", want.line, got.Message, wantMessage)
	}
	assertTextMessage(t, want.line, got)
}

// assertTextMessage checks that a text record's message is a trimmed suffix of
// the trimmed line, so redaction and templates always see the original bytes.
func assertTextMessage(t *testing.T, line string, got record.Record) {
	t.Helper()
	if got.Format != record.FormatText {
		return
	}
	if !strings.HasSuffix(strings.TrimSpace(line), got.Message) {
		t.Errorf("Parse(%q).Message = %q, not a suffix of the trimmed line", line, got.Message)
	}
	if got.Message != strings.TrimSpace(got.Message) {
		t.Errorf("Parse(%q).Message = %q has surrounding whitespace", line, got.Message)
	}
}

func FuzzParse(f *testing.F) {
	seeds := []string{
		`[12-3] 2026-03-01T13:00:00.000+01:00 INFO - [Indexer] built index`,
		`[pod/api-7f9c/app] (worker-2) 2026-03-01T12:00:00Z WARN slow`,
		`2026-03-01 12:00:00.123 UTC [4242] ERROR:  relation missing`,
		`[2026-03-01T12:00:00.000000+00:00] production.ERROR: payment failed {"order":42} []`,
		`12:00:00.123 [main] WARN c.e.Demo - slow`,
		`<3>payment failed`,
		`Mar 01, 2026 12:00:00 PM orders.Story start`,
		`2026-03-01T12:00:00.000Z|WARN|orders.payments|timeout`,
		`2026-03-01T12:00:04.750Z ERROR 1 --- [orders] [nio-8080-exec-6] orders.payments : failed`,
		`INFO:orders.http:GET /health 200`,
		`fail: Shop.Api.Orders[0] Order 42 failed`,
		`2026-03-01T12:00:00Z stdout F {"level":"info","msg":"ready"}`,
		`2026-03-01T12:00:00Z stderr F level=error msg="boom"`,
		`  WARNING:root:disk low  `,
		`{"time":"2026-03-01 12:00:00 UTC","msg":"x"}`,
		`{"@t":"2026-03-01T12:00:00Z","log":{"level":"ERROR"},"message":"x"}`,
		`[` + strings.Repeat("a", 70) + `] 2026-03-01T12:00:00Z ERROR x`,
	}
	for _, seed := range seeds {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, line string) {
		assertTextMessage(t, line, record.Parse(line))
	})
}

func TestParseExtraKeepsLogObject(t *testing.T) {
	got := record.Parse(`{"log":{"level":"ERROR"},"message":"x"}`).Extra()
	want := []record.Field{{Key: "log", Kind: record.KindObject}}
	if len(got) != 1 || got[0] != want[0] {
		t.Errorf("Extra() = %+v, want %+v", got, want)
	}
}

func TestParseFields(t *testing.T) {
	got := record.Parse(`{"s":"a b","n":1.5,"t":true,"z":null,"o":{"k":1},"a":[1],"msg":"m"}`).Fields
	want := []record.Field{
		{Key: "s", Kind: record.KindString, Value: "a b"},
		{Key: "n", Kind: record.KindNumber, Value: "1.5"},
		{Key: "t", Kind: record.KindBool, Value: "true"},
		{Key: "z", Kind: record.KindNull},
		{Key: "o", Kind: record.KindObject},
		{Key: "a", Kind: record.KindArray},
		{Key: "msg", Kind: record.KindString, Value: "m"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d fields, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("field %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}
