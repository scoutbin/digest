# digest - product spec

Status: `draft`

## 1. Purpose and users

digest turns logs into readable facts.

**Purpose:** digest gives agents and humans fast, high-signal context from log files. It turns a large log into the parts that matter: what went wrong, which problems repeat, where they are and when they happened. It does this in one cheap pass, and the output is a fraction of the input's size. An agent should be able to read the result instead of the log.

**Problem:** A log file answers "what went wrong" only after someone scrolls, greps and counts. In CI or in an agent's context window, the log is often too long to read at all, and pasting it in costs tokens, exposes secrets and personal data, and buries the signal. digest reads the logs and prints a short, deterministic summary, apart from the milliseconds in the read time line: how much there is, how bad it is, when it happened and which problems repeat.

**Users:**

- Coding agents and automation that need log context before they act.
- Developers triaging log files.
- CI jobs that want a readable summary of a service or test log and an optional failure gate.

The alias is `dg`.

**Guiding principle:** maximise context per byte without leaking data. When a trade-off comes up, this principle decides it:

- `--json` is a first-class output, not an afterthought. It carries the same facts as the human output, has a stable schema and stays valid JSON in every success and `--fail-on` case.
- Output is bounded. Its size depends on how many distinct problems there are, not on how long the log is.
- Every problem points back to `path:line`, so a reader can open the exact source lines.
- Redaction protects data without destroying context. A masked value still shows what kind of value it was (an IP, an email, an IBAN, a secret) and keeps its non-identifying structure. It never shows the identifying content (section 6).
- Facts are deterministic, so two runs can be compared and output can be cached. JSON output is fully deterministic. Human output is deterministic except the milliseconds in the read time line.

**Primary use cases:**

1. Agent context. An agent runs `dg --json app.log` and reasons over problem groups instead of raw lines.
2. Local triage. `dg app.log` answers "what is in this 300 MB log?" on one screen.
3. CI summary and gate. Run digest on a job's logs, show the summary, fail the job when errors are present.

## 2. Core concepts

- **Source:** one input, either a file path exactly as given or stdin, shown as `-`.
- **Record:** one log entry, which is one line plus the continuation lines and exception lines that join it. It has a source, a line number, a format, an optional timestamp, an optional level, a message and, for structured formats, fields.
- **Format:** JSON, logfmt or text, detected per line.
- **Level:** one of `fatal`, `error`, `warn`, `info`, `debug`, `trace`, or `none` when no level is recognised.
- **Template:** the message with variable parts replaced by placeholders (`<num>`, `<id>`, `<ip>`, `<str>`) and sensitive values replaced by their kind (`<email>`, `<secret>`, ...).
- **Mask:** the replacement for a sensitive value. It hides the identifying content and keeps the value's kind and shape (section 6).
- **Group:** all `warn`, `error` and `fatal` records that share a level and a template.
- **Sample:** the first record of a group, redacted (section 6).
- **Fact:** a number, a time, or a template with numbers attached. Every fact can be checked against the input.

## 3. CLI

`digest [flags] [path...]`, also run as `dg`. The bare command does the work. spine's built-in commands sit next to it (section 12).

| Invocation                                       | What it does                                                                                                                     |
| ------------------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------- |
| `dg app.log`                                     | Reads one file.                                                                                                                  |
| `dg a.log b.log`                                 | Reads the files in argument order, aggregates their facts and adds a per-source table.                                           |
| `cmd \| dg`                                      | No path and stdin piped: reads stdin as source `-`.                                                                              |
| `dg - extra.log`                                 | Reads stdin, then the file. `-` may appear at most once.                                                                         |
| `dg -` on a terminal                             | Reads until end of input (Ctrl-D). Not an error.                                                                                 |
| `dg` on a terminal                               | Usage error, exit 2.                                                                                                             |
| `dg -- -odd.log version`                         | Everything after `--` is a path.                                                                                                 |
| `dg version`, `info`, `check`, `upgrade`, `help` | The spine built-in. A command name wins as the first positional. `dg ./version` or `dg -- version` reads a file named `version`. |
| `dg app.log version`                             | Two files. Only the first positional can select a command.                                                                       |

Flags may come before or after paths.

digest has three flags of its own: `--fail-on` and `--level`, which take the same level names, and `--oneline`.

**`--fail-on <level>`** gates the exit code.

- It accepts `fatal`, `error`, `warn`, `info`, `debug` or `trace`, case-insensitive. Only these canonical names are accepted, not input aliases such as `warning` or `err`.
- The order is fatal > error > warn > info > debug > trace. `none` records never trigger it.
- An empty value (`--fail-on ""`) means off, which is the default. When the flag is given more than once, the last value wins.
- It has no short form.
- It evaluates every record, whatever `--level` shows.

**`--level <level>`** filters the groups that are shown.

- It accepts the same names as `--fail-on`, with the same parsing. An invalid value is a usage error, exit 2. An empty value, which is the default, shows every group.
- Only groups at or above the level are shown, in human and in `--json` output. Groups exist for warn, error and fatal only, so `warn`, `info`, `debug` and `trace` show every group, and `--level error` cuts the warn groups.
- Counts stay whole: the level headers, the `levels:` row, the sources table, the summary and the `levels` object in JSON include records of every level, shown or not. Nothing is hidden silently.
- It has no short form.

**`--oneline`** prints a one-line status instead of the summary.

- The line starts with a status word: the highest problem level present, `fatal`, `error` or `warn`, or `ok` when there is none. `--level` raises the lowest level that counts, so `--level error` reports `ok` for a log with only warns.
- After the status come the record count of each problem level present, highest first, the number of groups at those levels and the total records, for example `fatal  1 fatal, 3 errors, 1 warn in 4 groups, 5 records`. With the group limit reached, the group number ends in `+`.
- With a problem, it ends with the most frequent group of the highest level: `; top <level> x<count> <path:line>  <template>`. The template is cut to 60 runes.
- With no problem it reads `ok  no warn, error or fatal in <n> records`, and with no records `ok  no records (<n> lines read)`.
- `--fail-on` and the exit codes work as with the summary.
- With `--json` it prints one compact JSON object instead: `status` (`fatal`, `error`, `warn` or `ok`), `lines`, `records`, `levels` (whole counts, as in the full report), `groups`, `groups_capped` and `top`. `top` is the group in the same shape as an entry of the full report's `groups`, with its template uncut, or null for `ok`.
- It has no short form.

There are deliberately no flags to show more groups, hide samples or print raw lines.

**Exit codes**

| Code | When                                                                                                                                                        |
| ---- | ----------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 0    | Summary printed. The log's contents never change this unless `--fail-on` is set. Empty input is 0.                                                          |
| 1    | `--fail-on` is set and at least one record is at or above that level. The full summary goes to stdout first, then the `fail:` line to stderr.               |
| 2    | Usage error, invalid `--fail-on` value, `-` given twice, any path missing or unreadable, `dg` on a terminal with no path, or a read error. stdout is empty. |

**Streams.** stdout carries only the summary, and it is identical with or without `--fail-on`, apart from the milliseconds in the read time line. stderr carries errors, the `fail:` line and progress. With `--json`, stdout stays valid JSON when `--fail-on` triggers.

**Messages** (stderr, exact wording, the same on every OS). They say `digest`, not `dg`.

| Situation                                         | stderr                                                                                                                                                                 |
| ------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Bad paths (all reported in one run, nothing read) | `error: logs/web.lgo: no such file`, `error: logs/old/: is a directory`, `error: secrets.log: permission denied`, any other open failure: `error: <path>: cannot open` |
| Read error                                        | `error: logs/web.log: read failed: <underlying error>`                                                                                                                 |
| `dg` on a terminal                                | `error: no input: give a file path or pipe logs to stdin`, then `Run 'digest help' for usage.`                                                                         |
| Likely mistyped command                           | `error: chekc: no such file`, then `Did you mean 'digest check'?`                                                                                                      |
| `-` twice                                         | `error: '-' (stdin) can be given only once`, then `Run 'digest help' for usage.`                                                                                       |
| Invalid `--fail-on`                               | `error: invalid --fail-on "warning": use fatal, error, warn, info, debug or trace`, then `Run 'digest help' for usage.`                                                |
| digest flag used with a command                   | spine's existing message                                                                                                                                               |
| `--fail-on` triggered                             | `fail: 256 records at or above error (--fail-on error)`, with `1 record` for one                                                                                       |

The typo hint appears only when the word is the first positional, does not exist as a file, contains no path separator or `.`, and is within edit distance 2 of a command name. A preceding `--` does not suppress it. It is printed once, after every `error:` line.

Paths and underlying error text in these messages are control-escaped exactly as on stdout (section 8).

**Progress.** Progress is shown on stderr only, only when stdout and stderr are both terminals and `--json` is off, through spine's `term.Reporter`. When every source is a file, a bar tracks bytes read against their total size. When stdin is a source, a spinner shows `Reading stdin`. The task finishes with `✓ Read 2 files`, `✓ Read stdin` or `✓ Read stdin and 1 file`, or fails with `✗ Read failed` before the error lines. Progress never affects stdout.

**Help** (`dg --help`):

```
Turn logs into readable facts

Usage:
  digest [flags] [path...]
  digest <command> [flags]

Commands:
  version  Print version, commit, build time and OS/arch
  info     Print executable path, install channel and version
  check    Check for a newer release (exit 1 if one is available)
  upgrade  Upgrade to the latest release using the method matching how digest was installed
  help     Show help for the program or a command

Arguments:
  [path...]  Log files to read in order; none or '-' reads stdin

Flags:
      --version          Print version information
      --fail-on <value>  Exit 1 if any record is at or above this level: fatal, error, warn, info, debug, trace

Global flags:
  -h, --help      Show help
      --json      Output machine-readable JSON
      --no-color  Disable colored output (env NO_COLOR)

Run 'digest help <command>' for more information on a command.
```

## 4. Input

**Opening.** Before reading anything, digest opens every path. Each one that is missing, unreadable or a directory is reported (section 3), then it exits 2. A path given twice is read twice.

**Lines.**

- Input is split on `\n`, and a trailing `\r` is removed, so CRLF files give the same facts.
- A UTF-8 byte order mark at the start of each source is removed.
- ANSI color codes (`ESC [`, any digits, `;` and `:`, then a letter) are removed from each line before it is parsed, and from the string values of JSON and logfmt records, where they can be written as an escape such as `\u001b`. A colored log gives the same facts as a plain one.
- Each maximal run of invalid UTF-8 bytes is replaced with one U+FFFD.
- Blank lines are skipped.
- Line numbers are 1-based per source and count every physical line.

**Formats, detected per line,** first match wins. Real streams mix formats, so detection is never done per file.

| Format | Line is this format when                                                                                                                                                                     | Timestamp from                                                                                                    | Level from                                                                                                                     | Message from                                                                   |
| ------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------ |
| JSON   | it parses as one JSON object, alone or as the payload after a timestamp prefix                                                                                                               | first present of `time`, `ts`, `timestamp`, `@timestamp`, `@t`, `asctime`, `Timestamp`, else the timestamp prefix | first present of `level`, `lvl`, `severity`, `log.level`, `@l`, `levelname`, `LogLevel` (top-level keys, `log.level` as below) | first present of `msg`, `message`, `event`, `@m`, `@mt`, `Message`, else empty |
| logfmt | every space-separated token is `key=value` (value bare or double-quoted with escapes) and at least one key is a known level or message key, alone or as the payload after a timestamp prefix | same keys                                                                                                         | same keys                                                                                                                      | same keys                                                                      |
| text   | always (fallback)                                                                                                                                                                            | the stamp of the text header, if any                                                                              | the text header                                                                                                                | the rest of the line after the text header                                     |

A logfmt value may be empty: a bare `key=` is the same as `key=""`.

The `@` keys are those of Serilog's Compact Log Event Format, which leaves out the level of an information event. So a JSON or logfmt record with an `@t` key and no level key present is info, whichever key the time came from (a record with both `timestamp` and `@t` is info too). A level key that is present but has no usable value, such as a JSON `null` or an unknown level name, still counts as present, so the record is `none`, not info. `event` is the message key of structlog. `asctime` and `levelname` are the keys of python-json-logger, and `Timestamp`, `LogLevel` and `Message` those of .NET's `AddJsonConsole`. Key names are case-sensitive, and the added keys come last in each list, so they never change the choice for a record that has an older key. Because the key lists are shared, a line such as `event=signup user=bob` is logfmt.

In JSON, `log.level` is a top-level key with that name, or else the `level` key of a top-level `log` object, as Spring Boot's `ecs` structured format writes it. Only an object counts: a `log` string, as in Docker's JSON log files, or a `log` object without `level`, is not present. In logfmt, `log.level` is only the key with that name. The `log` object stays in the sample as `log={...}`.

**Timestamps.**

- digest reads ISO 8601 date-times: the date as `YYYY-MM-DD` or `YYYY/MM/DD`, then `T` or one space, then `hh:mm:ss`, an optional fraction written with `.` or `,`, and an optional zone. The zone is `Z`, a numeric offset attached to the time (`+hh`, `+hhmm`, `+hh:mm`, or the same with `-`), or an offset with minutes after one space (`+hhmm`, `+hh:mm`, or the same with `-`). One space and `UTC` or `GMT` may follow, with or without an offset before it. `2026-03-01 13:00:00 +0100`, `2026/03/01 12:00:00` and `2026-03-01 12:00:00.123 UTC` are all valid.
- A timestamp without a zone is UTC. Other zone names, such as `CET`, are not part of the timestamp, so the time is read as UTC. digest never uses the machine's time zone.
- In JSON and logfmt, a numeric value is Unix epoch seconds or milliseconds, told apart by magnitude: above 1e11 is milliseconds. Both allow a fraction and an exponent, as in `1772366400.5` and `1772366404800.5`. An epoch value longer than 64 characters is untimed.
- In a text header, the fraction of a stamp, in a date-time or a clock, has at most 18 digits. A longer fraction is not a stamp. JSON and logfmt time values have no such limit.
- A text header also reads the stamp of java.util.logging's SimpleFormatter: `Mon DD, YYYY h:mm:ss AM` or `PM`, with an English three-letter month, a day and an hour of one or two digits, and a 12-hour clock where `12:00:00 AM` is midnight. It has no zone, so it is UTC. `Mar 01, 2026 12:00:00 PM` is `2026-03-01T12:00:00Z`.
- A timestamp before `2000-01-01T00:00:00Z` or after `9999-12-31T23:59:59.999Z` leaves the record untimed in every format, so an unset clock (`"time":0`, `1970-01-01 00:00:05`) cannot distort the span and rate. In a text header, a timestamp outside this range is still a stamp, so `1970-01-01 00:00:05 alert x` is an untimed fatal record with message `x`.
- Every timestamp is cut to whole milliseconds when read, so a shown time is never later than the logged one, with one exception: an epoch in seconds is rounded to the nearest millisecond, because loggers write it as a binary float, such as zap's `1772366400.2499998` for `.250`. An epoch in milliseconds is cut. Epoch values are read from their decimal text, not through a binary float. All facts use the cut or rounded value.
- Anything else leaves the record untimed.

**Key choice.** For timestamp, level and message, the first key present in list order is used, even when its value does not parse. The record is then untimed or `none`; later keys are not tried.

**Levels.** Anything not in this table is `none`.

| Level | Accepted (case-insensitive)                                     | Numeric (JSON only, pino/bunyan) |
| ----- | --------------------------------------------------------------- | -------------------------------- |
| fatal | fatal, critical, crit, panic, alert, emergency, emerg, ftl, crt | 60                               |
| error | error, err, severe, failure                                     | 50                               |
| warn  | warn, warning, wrn                                              | 40                               |
| info  | info, inf, information, informational, notice                   | 30                               |
| debug | debug, dbg                                                      | 20                               |
| trace | trace, trc, verbose, vrb, finer, finest, silly                  | 10                               |

The canonical names are the six in the first column. The others are aliases.

.NET's console logger writes the short names `fail`, `dbug` and `trce`, and java.util.logging writes `CONFIG` and `FINE`. `fail` is error, `dbug` and `fine` are debug, `trce` is trace and `config` is info, only in a text header and only when followed by `:`, as in `fail: Shop.Api.Orders[0]` and `FINE: config loaded`. Anywhere else they are not level names, so `FAIL src/cart.test.ts` and `{"level":"fail"}` are `none`. java.util.logging's other names, `SEVERE`, `WARNING`, `INFO`, `FINER` and `FINEST`, are in the table.

Winston's `http` is info, but only as a JSON or logfmt level value, in any case, and in a text line only as the prefix `http: ` at the start of the line, in lowercase, as `format.simple()` writes it. The message is the text after it. `http://x`, `HTTP/1.1 200 OK`, `HTTP: x`, `see http: docs` and `2026-03-01T12:00:00Z http GET /` have no level from `http`. npm's `verbose` is trace, as in Serilog, so winston's `verbose` is trace too.

**Text header.** A text line is a header followed by the message. The header is read left to right over tokens, which are runs of non-whitespace characters, and is made of these parts:

- **Group:** text from an opening `[`, `(` or `<` to the first matching `]`, `)` or `>`, at most 64 bytes including both brackets, followed by whitespace, the end of the line, or a single `:` and then whitespace or the end of the line. A group may contain spaces and counts as one token. Its content is the text between the brackets with surrounding spaces removed.
- **Separator:** a token of 1 to 3 characters, each one of `-`, `|`, `:` and `>`, such as `-`, `---`, `|` or `->`.
- **Filler:** a group, a separator, or any other token whose next token is a separator. That pair counts as two tokens.
- **Stamp:** a timestamp as defined under Timestamps, or a clock: `hh:mm:ss` with an optional fraction written with `.` or `,`. A stamp outside a group must be followed by whitespace, a `|` glued to it, or the end of the line. A java.util.logging stamp is also a stamp, followed by whitespace or the end of the line. A group is a stamp when its content is a stamp, as `[2026-03-01 12:00:00,123]`, or a stamp, one space and a level name, as `[12:00:00 INF]`, which gives both. A date or time that is not a valid calendar value is not a stamp. A clock has no date, so its record stays untimed.
- **Level:** a level name written bare (`WARN`), as a group's content (`[WARN]`, `[ WARN ]`, `<warn>`, `(WARN)`), or followed by `:`. After that `:` the message may continue in the same token, so `WARNING:root:disk low` is a warn line, and its message follows the header tail rule below. On a stamped line, a name followed by `:` may also have a channel and a `.` before it, as in `production.ERROR:`. The name is then the part after the last `.`. On a stamped line a bare level may also be followed by a `|` glued to it, as in `2026-03-01T12:00:00Z|WARN|orders|slow`, where the stamp and the level are each followed by one glued `|`, which is dropped. Only a `|` before any `:` of the token counts.

The header is read in this order:

1. **Lead.** When the line does not start with a stamp, up to two tokens that are each a filler or a level may come first. When a stamp follows them, they are dropped, and a level among them becomes the record's level. Otherwise the lead does not count, and the line is read from its start as a line without a stamp. When both lead tokens are levels, the first counts.
2. **Stamp.** A line with a stamp is stamped, whether or not the stamp gives a time.
3. **Level.** Unless the lead or the stamp gave one, the level is the next token, or the token after at most three filler tokens. On a line without a stamp, only groups are fillers. When both the lead and the stamp give a level, the lead's level counts.
4. **Message.** With a level, the message starts after the level, or after the stamp when the level came before or inside it, and one separator token at that point is dropped. Without a level, the message starts after the stamp, or at the start of the line when there is no stamp. The message runs to the end of the line, without leading or trailing whitespace. It is always a suffix of the line without its surrounding whitespace, so templates and redaction see the same boundaries for every header shape.

A level is matched case-insensitively. On a line without a stamp, a bare level token, one that is not a group's content and has no `:`, counts only as a canonical name in any case or as an alias in upper case.

**Prefix level.** Before the header is read, a line that is not indented and starts with one of these is a text record with that level and no time, and the message is the rest of the line:

- sd-daemon's priority, written by systemd services and .NET's `AddSystemdConsole`: `<N>` with N one digit from 0 to 7, followed directly by a character that is not a blank. 0, 1 and 2 are fatal, 3 is error, 4 is warn, 5 and 6 are info and 7 is debug. `<html>`, `<10>x`, `<8>x`, `<3>` alone and `<3> x` are not this prefix.
- Winston's `http: `, as under Levels.

**Header tail.** After a level that the header step read, one of these closed shapes is dropped from the start of the message, and the message stays a suffix of the line. A line that does not match a shape keeps its message.

- **Spring Boot console:** `<pid> --- [<app>] [<thread>] <logger> :` or `<pid> --- [<thread>] <logger> :`, then the message. The pid is digits, `---` is a token, the groups are one or two bracketed groups, the logger is one token and the colon is a token of its own. Spring pads the logger with blanks.
- **Thread and logger with a dash:** `[<thread>] <logger> - ` or `[<thread>] <logger> -- ` right after the level, as log4j2 writes it, or only `<logger> - ` and `<logger> -- ` when a bracketed group came before the level, as logback's default does (`12:00:00.123 [main] INFO c.e.Y -- msg`). The logger is one token of ASCII letters, digits, `_`, `.` and `$`. A level that is itself a group, and a line without a thread, keep their `logger - msg`.
- **Glued level and logger:** when the level's colon is directly followed by text, as in Python's `logging.basicConfig` and uvicorn's app lines, `<name>:` is dropped, where the name is a logger in the sense above and the text after its colon does not start with `//`. `INFO:orders.http:GET /health 200` has message `GET /health 200`. `ERROR: database: connection lost` (a blank after the level colon), `ERROR:db unreachable: retry` and `ERROR:http://x` keep their message.

Text lines that must parse:

| Line                                                                        | Time                       | Level | Message                                     |
| --------------------------------------------------------------------------- | -------------------------- | ----- | ------------------------------------------- |
| `2026-03-01T12:00:00Z ERROR db timeout`                                     | `2026-03-01T12:00:00Z`     | error | `db timeout`                                |
| `2026-03-01 12:00:00,123 [main] WARN retry 3`                               | `2026-03-01T12:00:00.123Z` | warn  | `retry 3`                                   |
| `[12-3] 2026-03-01T13:00:00.000+01:00 INFO - [Indexer] built`               | `2026-03-01T12:00:00Z`     | info  | `[Indexer] built`                           |
| `api-1 \| 2026-03-01T12:00:00Z ERROR boom`                                  | `2026-03-01T12:00:00Z`     | error | `boom`                                      |
| `2026-03-01 12:00:00,123 - orders - ERROR - payment failed`                 | `2026-03-01T12:00:00.123Z` | error | `payment failed`                            |
| `2026/03/01 12:00:00 [error] 31#31: connect() failed`                       | `2026-03-01T12:00:00Z`     | error | `31#31: connect() failed`                   |
| `[2026-03-01 12:00:00,123] ERROR in app: exception on /orders`              | `2026-03-01T12:00:00.123Z` | error | `in app: exception on /orders`              |
| `[2026-03-01T12:00:00.000000+00:00] production.ERROR: payment failed`       | `2026-03-01T12:00:00Z`     | error | `payment failed`                            |
| `12:00:00.123 [main] WARN c.e.Demo - slow`                                  | untimed                    | warn  | `c.e.Demo - slow`                           |
| `[12:00:00 ERR] payment failed`                                             | untimed                    | error | `payment failed`                            |
| `WARNING:root:disk low`                                                     | untimed                    | warn  | `disk low`                                  |
| `[ERROR] disk full`                                                         | untimed                    | error | `disk full`                                 |
| `error: disk full`                                                          | untimed                    | error | `disk full`                                 |
| `Error response from daemon`                                                | untimed                    | error | `response from daemon`                      |
| `WARNING disk low`                                                          | untimed                    | warn  | `disk low`                                  |
| `<3>payment failed`                                                         | untimed                    | error | `payment failed`                            |
| `<html>`                                                                    | untimed                    | none  | `<html>`                                    |
| `http: request completed {"status":200}`                                    | untimed                    | info  | `request completed {"status":200}`          |
| `http://x/y`                                                                | untimed                    | none  | `http://x/y`                                |
| `FINE: config loaded`                                                       | untimed                    | debug | `config loaded`                             |
| `Mar 01, 2026 12:00:00 PM orders.Story start`                               | `2026-03-01T12:00:00Z`     | none  | `orders.Story start`                        |
| `2026-03-01T12:00:00.000Z\|WARN\|orders.payments\|payment provider timeout` | `2026-03-01T12:00:00Z`     | warn  | `orders.payments\|payment provider timeout` |
| `ERROR: database: connection lost`                                          | untimed                    | error | `database: connection lost`                 |
| `WARN retry - 3 left`                                                       | untimed                    | warn  | `retry - 3 left`                            |
| `Alert sent to ops`                                                         | untimed                    | none  | `Alert sent to ops`                         |
| `[node-tantivy] indexing started`                                           | untimed                    | none  | `[node-tantivy] indexing started`           |
| `- Error handling improved`                                                 | untimed                    | none  | `- Error handling improved`                 |
| `Deadline 2026-03-01T12:00:00Z passed`                                      | untimed                    | none  | `Deadline 2026-03-01T12:00:00Z passed`      |
| `2026-03-01T12:00:00Z user error count 3`                                   | `2026-03-01T12:00:00Z`     | none  | `user error count 3`                        |
| `java.lang.Error: boom`                                                     | untimed                    | none  | `java.lang.Error: boom`                     |

**Timestamp prefix.** Log collectors such as `kubectl logs --timestamps`, `docker logs -t`, CI runners and container runtimes write a timestamp before each line of the program they collect. A line that is not JSON or logfmt on its own is read as a prefix and a payload when all of these hold:

- Its text header has a stamp, and neither the lead nor the stamp gives a level.
- The payload is the rest of the line after the stamp, without a stream tag at its start. A stream tag is `stdout` or `stderr`, one space, `F` and one space, as container runtimes write a complete line.
- The payload parses as JSON or as logfmt by the rules in the format table, JSON first. The payload must be the whole rest of the line.

The line is then a JSON or logfmt record built from the payload, and it counts under that format in `input.formats`. Level, message and fields come from the payload only, so the prefix never appears in a template or sample. The time is the payload's time when the payload gives one, and otherwise the stamp's time. A clock or an out-of-range stamp gives no time. The payload is read once: it is never split into a prefix and payload again. This check comes right after the stamp, before the level step of the text header.

Every other line stays text: a payload that does not parse, a JSON object followed by more text, words between the stamp and the payload, a partial-line tag `P`, and a lead or stamp that gives a level.

Lines with a timestamp prefix that must parse:

| Line                                                                     | Format | Time                       | Level | Message                               |
| ------------------------------------------------------------------------ | ------ | -------------------------- | ----- | ------------------------------------- |
| `2026-03-01T12:00:00.123456789Z {"level":"error","msg":"db timeout"}`    | JSON   | `2026-03-01T12:00:00.123Z` | error | `db timeout`                          |
| `2026-03-01T12:00:00.123456789Z stdout F {"level":"info","msg":"ready"}` | JSON   | `2026-03-01T12:00:00.123Z` | info  | `ready`                               |
| `2026-03-01T12:00:05Z {"time":"2026-03-01T12:00:00Z","msg":"slow"}`      | JSON   | `2026-03-01T12:00:00Z`     | none  | `slow`                                |
| `2026-03-01T12:00:05Z {"time":0,"msg":"x"}`                              | JSON   | `2026-03-01T12:00:05Z`     | none  | `x`                                   |
| `api-1 \| 2026-03-01T12:00:00Z level=warn msg="cache cold"`              | logfmt | `2026-03-01T12:00:00Z`     | warn  | `cache cold`                          |
| `12:00:00.123 {"level":"info","msg":"x"}`                                | JSON   | untimed                    | info  | `x`                                   |
| `2026-03-01T12:00:00Z stdout P {"level":"info","msg":"par`               | text   | `2026-03-01T12:00:00Z`     | none  | `stdout P {"level":"info","msg":"par` |
| `2026-03-01T12:00:00Z {"msg":"x"} done`                                  | text   | `2026-03-01T12:00:00Z`     | none  | `{"msg":"x"} done`                    |
| `2026-03-01T12:00:00Z got {"msg":"x"}`                                   | text   | `2026-03-01T12:00:00Z`     | none  | `got {"msg":"x"}`                     |
| `2026-03-01T12:00:00Z user=bob action=login`                             | text   | `2026-03-01T12:00:00Z`     | none  | `user=bob action=login`               |
| `2026-03-01T12:00:00Z ERROR {"msg":"x"}`                                 | text   | `2026-03-01T12:00:00Z`     | error | `{"msg":"x"}`                         |
| `Deadline: {"msg":"x"}`                                                  | text   | untimed                    | none  | `Deadline: {"msg":"x"}`               |

**Continuation lines.** A line starting with a space or tab that follows a record in the same source belongs to that record. It is counted as a continuation, not a record, so indented stack traces do not inflate counts. An indented line with no previous record in its source is a text record, whatever its content. Continuations never cross sources.

**Category lines.** By default, .NET's console logger writes `level: Category[EventId]` on one line and the message on the next, indented. A text record with a level whose message is one token ending in `[`, one or more ASCII digits and `]` is a category line. Its first continuation line, unless that is an exception line (below), completes the message: the message becomes the token, one space, and that line without leading or trailing whitespace. The line still counts as a continuation, and later continuation lines add nothing. A category line gives the same facts as the single-line layout `level: Category[EventId] message`. A message is a suffix of its record's first line, except for a completed category line, a java.util.logging record and an uncaught Python traceback, whose messages are suffixes of a later line.

**Exception lines.** Python, Java, .NET, Node.js and Go write some lines of an exception or a crash without indentation. An exception line that follows a record in the same source belongs to that record, as a continuation line does. It is counted as a continuation and is never part of a sample. An exception line with no previous record in its source is a text record. Lines are matched whole, and these are the only exception lines:

1. **Traceback header:** `Traceback (most recent call last):`, after a record of level error or fatal. After a record of any other level, or with no previous record, it starts a record (below).
2. **Chain sentence:** `During handling of the above exception, another exception occurred:` or `The above exception was the direct cause of the following exception:`.
3. **Python exception line:** the first line after a traceback header that is neither blank nor indented, when it starts with a name and the name is the whole line or is followed by `:` and then a space or the end of the line. The name is one or more identifiers joined by `.`, each an ASCII letter or `_` followed by ASCII letters, digits and `_`, and is not a level name of the Levels table. So `ValueError: invalid literal` and `KeyboardInterrupt` are exception lines there. Any other line after the frames ends the traceback and is read as usual.
4. **Qualified exception line:** a name of two or more identifiers joined by `.`, each made of ASCII letters, digits, `_` and `$` and not starting with a digit, whose last identifier ends in `Exception`, `Error` or `Throwable`. The name is the whole line or is followed by `:` and then a space or the end of the line, as in `java.net.SocketTimeoutException: Read timed out` and `System.InvalidOperationException: declined`. It needs no traceback header.
5. **Cause line:** `Caused by: ` followed by an exception line of the same shape as a qualified exception line, except that the name needs no `.`. So `Caused by: IOException: x` is a cause line and `Caused by: timeout` is not.
6. **Node.js crash header:** one token ending in `.js`, `.mjs` or `.cjs`, then `:` and one or more ASCII digits, as `/app/src/server.js:42`. The line right after it is the source line Node.js prints and is an exception line whatever it holds. The line after the source line is an exception line too when it is made of `^` characters, with optional leading whitespace. A blank line right after the header ends it, so the source line must follow without one. After the caret line, or after the source line when there is no caret line, blank lines may follow before the error line of the crash (below).
7. **Node.js trailer:** `Node.js v` followed by ASCII digits and `.`, as `Node.js v22.12.0`.
8. **JavaScript error line:** a line that starts with `Error`, `TypeError`, `RangeError`, `SyntaxError`, `ReferenceError`, `EvalError`, `URIError` or `AggregateError`, directly followed by `:` and then a space or the end of the line, after a record of level error or fatal. After a record of any other level, or with no previous record, it starts a record (below). Any other name, such as Python's `ValueError`, is not a JavaScript error line.
9. **Closing line:** `}`, `]`, `},` or `],` and nothing else, with optional trailing blanks. It ends the pretty-printed object or array of the record before it. Indented closing lines are continuation lines already.
10. **Go dump line:** after a record that a Go panic started (below), one of: a `[signal ` line ending in `]`, `goroutine ` followed by a digit and ending in `]:`, `created by ` followed by anything, `exit status ` followed by ASCII digits, or a call line, which ends in `)` and has no blank before its first `(`, as `main.main()` and `main.(*metrics).flush(...)`. The first other line ends the dump, and indented lines join the panic record as for any record.

Indented frames, Python caret lines, Java's tab-indented `at` and `... N common frames omitted` lines, and .NET's `--- End of inner exception stack trace ---` are continuation lines already.

**Records that an exception starts.** These lines are records of their own, untimed, with a level the line itself does not give. Indented lines and exception lines after them join them as for any record.

| Line                                                                                           | Starts a record when                                         | Level                              | Message                                                                                                   |
| ---------------------------------------------------------------------------------------------- | ------------------------------------------------------------ | ---------------------------------- | --------------------------------------------------------------------------------------------------------- |
| `Traceback (most recent call last):`                                                           | the record before it is not error or fatal, or there is none | error                              | the Python exception line that ends the traceback, else the header. After a chain sentence, the final one |
| JavaScript error line                                                                          | the record before it is not error or fatal, or there is none | error                              | as the line is parsed: `Error: boom` is `boom`, `TypeError: x` is the whole line                          |
| JavaScript error line after a Node.js crash header, its source and caret lines and blank lines | always                                                       | fatal                              | as for the line above                                                                                     |
| `Exception in thread "T" X`, where X has the shape of the name and text of an exception line   | always                                                       | fatal when T is `main`, else error | X                                                                                                         |
| `Unhandled exception. X`, where X has the same shape                                           | always                                                       | fatal                              | X                                                                                                         |
| `panic: ` followed by text                                                                     | always                                                       | fatal                              | as the line is parsed, which drops `panic:`                                                               |

A traceback after a warn record starts an error record, because it cannot be told apart from an uncaught exception, so a traceback written with `logger.warning(..., exc_info=True)` is reported as an error record of its own.

A Python exception line completes the message only of a record that a traceback header started. Inside a record that was logged as error or fatal, the record keeps its own message.

**java.util.logging layout.** SimpleFormatter writes a stamp line, such as `Mar 01, 2026 12:00:00 PM orders.Story start`, and then a level line, such as `INFO: starting`. A text record with a java.util.logging stamp, no level, and a message of at most two words without a tab is a stamp line. When the next non-blank line is unindented and is `SEVERE`, `WARNING`, `INFO`, `CONFIG`, `FINE`, `FINER` or `FINEST` in upper case, directly followed by `:` and then a space or the end of the line, it is a continuation line that gives the record its level and message, read as the level line alone. The time stays that of the stamp line. Any other line after a stamp line is read as usual, and a later level line is a record of its own.

Exception lines that must join the record before them, and lines that must not. A record in this table is an error record, such as `2026-03-01T12:00:00Z ERROR charge failed`:

| Read after                                 | Line                                                                   | Exception line |
| ------------------------------------------ | ---------------------------------------------------------------------- | -------------- |
| a record                                   | `Traceback (most recent call last):`                                   | yes            |
| a traceback header and its indented frames | `ValueError: invalid literal for int() with base 10: 'x'`              | yes            |
| a traceback header and its indented frames | `KeyboardInterrupt`                                                    | yes            |
| a traceback header and its indented frames | `Warning: deprecated call`                                             | no             |
| a traceback header and its indented frames | `2026-03-01 12:00:00,123 - shop.orders - INFO - retry`                 | no             |
| a record                                   | `ValueError: invalid literal for int() with base 10: 'x'`              | no             |
| a record                                   | `During handling of the above exception, another exception occurred:`  | yes            |
| a record                                   | `The above exception was the direct cause of the following exception:` | yes            |
| a record                                   | `java.net.SocketTimeoutException: Read timed out`                      | yes            |
| a record                                   | `java.lang.NullPointerException`                                       | yes            |
| a record                                   | `com.example.shop.Outer$PaymentDeclinedException: declined`            | yes            |
| a record                                   | `System.InvalidOperationException: Order 42 failed`                    | yes            |
| a record                                   | `Caused by: java.net.SocketTimeoutException: Read timed out`           | yes            |
| a record                                   | `Caused by: flaky network`                                             | no             |
| a record                                   | `c.e.s.ShopApplication: started`                                       | no             |
| a record                                   | `java.lang.ErrorHandler: started`                                      | no             |
| a record                                   | `/app/src/server.js:42`                                                | yes            |
| a Node.js crash header                     | `throw new Error('boom');`                                             | yes            |
| a Node.js crash header and its source line | `^`                                                                    | yes            |
| a record                                   | `/app/src/server.js:42 listening`                                      | no             |
| a record                                   | `Error: boom`                                                          | yes            |
| a record                                   | `TypeError: x is not a function`                                       | yes            |
| a record                                   | `TypeError`                                                            | no             |
| a record                                   | `Errors: x`                                                            | no             |
| a record                                   | `Caused by: IOException: x`                                            | yes            |
| a record                                   | `Caused by: IOException`                                               | yes            |
| a record                                   | `Caused by: timeout: x`                                                | no             |
| a record                                   | `}`, `]`, `},` or `],`                                                 | yes            |
| a record                                   | `} else {`                                                             | no             |
| a record                                   | `{`                                                                    | no             |
| a record                                   | `}}`                                                                   | no             |
| nothing in the same source                 | `}`                                                                    | no             |
| a record                                   | `Node.js v22.12.0`                                                     | yes            |
| a record                                   | `Node.js v22 is out`                                                   | no             |
| nothing in the same source                 | `Traceback (most recent call last):`                                   | no             |

Lines written by common logging stacks that must parse, each read on its own (exception lines above join a previous record only when read after one, and the records that an exception starts get their level from the reader, not from the line):

| Line                                                                                                                                                                              | Format | Time                       | Level | Message                                                                  |
| --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------ | -------------------------- | ----- | ------------------------------------------------------------------------ |
| `{"level":50,"time":1772366400123,"pid":7,"hostname":"web-1","err":{"type":"Error"},"msg":"charge failed"}`                                                                       | JSON   | `2026-03-01T12:00:00.123Z` | error | `charge failed`                                                          |
| `{"level":"info","message":"listening","timestamp":"2026-03-01T12:00:00.123Z"}`                                                                                                   | JSON   | `2026-03-01T12:00:00.123Z` | info  | `listening`                                                              |
| `{"level":"http","message":"GET /health 200","timestamp":"2026-03-01T12:00:00.123Z"}`                                                                                             | JSON   | `2026-03-01T12:00:00.123Z` | info  | `GET /health 200`                                                        |
| `{"level":"silly","message":"cache probe","timestamp":"2026-03-01T12:00:00.123Z"}`                                                                                                | JSON   | `2026-03-01T12:00:00.123Z` | trace | `cache probe`                                                            |
| `Error: boom`                                                                                                                                                                     | text   | untimed                    | error | `boom`                                                                   |
| `/app/src/server.js:42`                                                                                                                                                           | text   | untimed                    | none  | `/app/src/server.js:42`                                                  |
| `Node.js v22.12.0`                                                                                                                                                                | text   | untimed                    | none  | `Node.js v22.12.0`                                                       |
| `info: Microsoft.Hosting.Lifetime[14]`                                                                                                                                            | text   | untimed                    | info  | `Microsoft.Hosting.Lifetime[14]`                                         |
| `fail: Shop.Api.OrdersController[0] Order 42 failed`                                                                                                                              | text   | untimed                    | error | `Shop.Api.OrdersController[0] Order 42 failed`                           |
| `dbug: Microsoft.EntityFrameworkCore.Infrastructure[10403]`                                                                                                                       | text   | untimed                    | debug | `Microsoft.EntityFrameworkCore.Infrastructure[10403]`                    |
| `trce: Shop.Api.Cache[7]`                                                                                                                                                         | text   | untimed                    | trace | `Shop.Api.Cache[7]`                                                      |
| `2026-03-01 12:00:00.123 crit: Shop.Api.Worker[9] worker stopped`                                                                                                                 | text   | `2026-03-01T12:00:00.123Z` | fatal | `Shop.Api.Worker[9] worker stopped`                                      |
| `12:00:00 warn: Shop.Api.Cache[3] cache cold`                                                                                                                                     | text   | untimed                    | warn  | `Shop.Api.Cache[3] cache cold`                                           |
| `FAIL src/cart.test.ts`                                                                                                                                                           | text   | untimed                    | none  | `FAIL src/cart.test.ts`                                                  |
| `{"level":"fail","msg":"x"}`                                                                                                                                                      | JSON   | untimed                    | none  | `x`                                                                      |
| `{"@t":"2026-03-01T12:00:00.1234567Z","@mt":"Order {OrderId} placed","OrderId":42}`                                                                                               | JSON   | `2026-03-01T12:00:00.123Z` | info  | `Order {OrderId} placed`                                                 |
| `{"@t":"2026-03-01T12:00:00.1234567Z","@mt":"Charge failed","@l":"Error","@x":"System.InvalidOperationException: declined"}`                                                      | JSON   | `2026-03-01T12:00:00.123Z` | error | `Charge failed`                                                          |
| `{"@t":"2026-03-01T12:00:00.1234567Z","@m":"Order 42 placed","@i":"a1b2c3d4"}`                                                                                                    | JSON   | `2026-03-01T12:00:00.123Z` | info  | `Order 42 placed`                                                        |
| `2026-03-01 13:00:00.123 +01:00 [ERR] Charge failed`                                                                                                                              | text   | `2026-03-01T12:00:00.123Z` | error | `Charge failed`                                                          |
| `ERROR:shop.orders:payment failed`                                                                                                                                                | text   | untimed                    | error | `payment failed`                                                         |
| `Traceback (most recent call last):`                                                                                                                                              | text   | untimed                    | none  | `Traceback (most recent call last):`                                     |
| `ValueError: invalid literal for int() with base 10: 'x'`                                                                                                                         | text   | untimed                    | none  | `ValueError: invalid literal for int() with base 10: 'x'`                |
| `{"event": "payment failed", "level": "error", "timestamp": "2026-03-01T12:00:00.123456Z"}`                                                                                       | JSON   | `2026-03-01T12:00:00.123Z` | error | `payment failed`                                                         |
| `event=signup user=bob`                                                                                                                                                           | logfmt | untimed                    | none  | `signup`                                                                 |
| `2026-03-01 12:00:00 [error    ] payment failed   order_id=42`                                                                                                                    | text   | `2026-03-01T12:00:00Z`     | error | `payment failed   order_id=42`                                           |
| `INFO:     127.0.0.1:54321 - "GET /orders HTTP/1.1" 200 OK`                                                                                                                       | text   | untimed                    | info  | `127.0.0.1:54321 - "GET /orders HTTP/1.1" 200 OK`                        |
| `[2026-03-01 12:00:00 +0000] [42] [INFO] Booting worker with pid: 42`                                                                                                             | text   | `2026-03-01T12:00:00Z`     | info  | `Booting worker with pid: 42`                                            |
| `2026-03-01T12:00:00.123Z  INFO 4242 --- [shop] [           main] c.e.s.ShopApplication                    : Started ShopApplication in 2.1 seconds`                              | text   | `2026-03-01T12:00:00.123Z` | info  | `Started ShopApplication in 2.1 seconds`                                 |
| `2026-03-01 12:00:00.123 ERROR 4242 --- [nio-8080-exec-1] c.e.s.OrderController                    : Order 42 failed`                                                             | text   | `2026-03-01T12:00:00.123Z` | error | `Order 42 failed`                                                        |
| `12:00:00.123 [main] INFO c.e.s.ShopApplication -- Started`                                                                                                                       | text   | untimed                    | info  | `Started`                                                                |
| `Caused by: java.net.SocketTimeoutException: Read timed out`                                                                                                                      | text   | untimed                    | none  | `Caused by: java.net.SocketTimeoutException: Read timed out`             |
| `{"@timestamp":"2026-03-01T13:00:00.123+01:00","@version":"1","message":"Started","logger_name":"c.e.s.ShopApplication","thread_name":"main","level":"INFO","level_value":20000}` | JSON   | `2026-03-01T12:00:00.123Z` | info  | `Started`                                                                |
| `{"@timestamp":"2026-03-01T12:00:00.123Z","log":{"level":"ERROR"},"message":"Order 42 failed"}`                                                                                   | JSON   | `2026-03-01T12:00:00.123Z` | error | `Order 42 failed`                                                        |
| `{"log":"boot ok","stream":"stdout","time":"2026-03-01T12:00:00.123Z"}`                                                                                                           | JSON   | `2026-03-01T12:00:00.123Z` | none  | empty                                                                    |
| `{"asctime": "2026-03-01 12:00:00,000", "levelname": "INFO", "name": "orders", "message": "starting"}`                                                                            | JSON   | `2026-03-01T12:00:00Z`     | info  | `starting`                                                               |
| `{"Timestamp":"2026-03-01T12:00:00.000Z","EventId":11,"LogLevel":"Error","Category":"Orders.Api","Message":"charge failed","State":{}}`                                           | JSON   | `2026-03-01T12:00:00Z`     | error | `charge failed`                                                          |
| `{"ts":1772366400.2499998,"level":"info","msg":"x"}`                                                                                                                              | JSON   | `2026-03-01T12:00:00.25Z`  | info  | `x`                                                                      |
| `<6>Microsoft.Hosting.Lifetime[14] Now listening on: http://127.0.0.1:8080`                                                                                                       | text   | untimed                    | info  | `Microsoft.Hosting.Lifetime[14] Now listening on: http://127.0.0.1:8080` |
| `2026-03-01T12:00:04.750Z ERROR 1 --- [orders] [nio-8080-exec-6] orders.payments                          : payment failed for card ...`                                          | text   | `2026-03-01T12:00:04.75Z`  | error | `payment failed for card ...`                                            |
| `2026-03-01 12:00:00.250 DEBUG [main] o.app - config loaded: env=production`                                                                                                      | text   | `2026-03-01T12:00:00.25Z`  | debug | `config loaded: env=production`                                          |
| `12:00:00.123 [main] INFO  com.x.Y -- Started`                                                                                                                                    | text   | untimed                    | info  | `Started`                                                                |
| `INFO:orders.http:GET /health 200`                                                                                                                                                | text   | untimed                    | info  | `GET /health 200`                                                        |
| `CRT disk gone`                                                                                                                                                                   | text   | untimed                    | fatal | `disk gone`                                                              |

**Malformed and mixed input.** Nothing in the content is an error. A line that looks like JSON but does not parse falls through to logfmt, then text. A payload after a timestamp prefix that parses as neither leaves the line a text record. A text record with neither a time nor a level counts as unrecognized. Binary content is treated as text, bounded by the line limit, and `--json` reports it as `input.binary` (section 9).

**Streaming.** digest makes one pass over each source in turn, reading as it goes. Output is written once, after the last source ends.

## 5. Templates and groups

A template is built from the message. For JSON and logfmt the template comes from the message only, never from other fields. The steps run in this order, each on what the previous steps left:

1. Double- or single-quoted spans become `<str>`, except a quoted word followed by `=` or `:`, which is a key and stays so that step 4 can mask its value.
2. IP addresses as defined in section 6 (IPv4 or IPv6, optional port) become `<ip>`.
3. Canonical UUIDs become `<id>`.
4. Every span that section 6 would mask becomes its kind placeholder: `<email>`, `<phone>`, `<iban>`, `<card>`, `<auth>` (scheme word and credential together: `Bearer 9f8e7d6c` becomes `<auth>`), `<jwt>`, `<userinfo>` (only the user and password: `https://ci:s3cr3t@git.example.com:8443/x` becomes `https://<userinfo>@git.example.com:8443/x`, and the host still gets its own placeholder when it is an IP), `<token>`, and `<secret>` or `<personal>` for values of sensitive `key=value`, `key: value` and `key => value` pairs, including anonymous bind parameters such as `@p0=` and `$1=`.
5. Each whitespace-separated token, after surrounding punctuation is trimmed, is split into segments on `/`, `?`, `&`, `#`, `=` and `:`. Steps 6 and 7 apply to each segment on its own, so routes keep their shape: `/api/v1/users/42` becomes `/api/v1/users/<num>`, `/orders/ord_7f3k2m9q?page=2` becomes `/orders/<id>?page=<num>`, `sku:48213` becomes `sku:<num>`, `host:8080` becomes `host:<num>` and `12:00:00` becomes `<num>:<num>:<num>`. Addresses were already replaced in step 2, so `[::1]:443` is `<ip>`, not split.
6. A segment of 8+ hex characters (`0-9`, `a-f`, `A-F`) with at least one digit and at least one letter becomes `<id>`, before the number rule: `Batch 035519fc failed` gives `Batch <id> failed`.
7. A segment that is an integer, decimal or hex `0x...`, optionally signed, optionally with a unit suffix of up to 3 letters or `%` (`250ms`, `1.5s`, `12KB`, `99%`, `0x1F`, `12345678`), becomes `<num>`. A segment of 8+ characters of letters, digits and `_ . - +` containing both a letter and a digit (`ord_7f3k2m9q`) becomes `<id>`, unless it is a class name (section 6), alone or after a namespace without digits: `Shop.Orders.OrderExecutor2` stays.
8. Whitespace runs collapse to one space, and the template is cut at 1 KiB on a rune boundary.

Templates use kind placeholders instead of the sample's shape-preserving masks, so one problem is one group. Two emails with different TLDs, or a card written with and without spaces, give the same template. A template never shows a value its sample would hide: `login failed for jane@example.com` gives `login failed for <email>`.

Records at `warn`, `error` and `fatal` are grouped by (level, template) across all sources. Info and lower levels are counted but not grouped, because grouping them mostly shows normal traffic.

## 6. Samples and redaction

Each group carries one sample: its first record in input order, redacted. The sample shows real context, such as route, status, host or job. digest never prints an unredacted line.

**Principle.** A mask hides all identifying content but keeps the value's kind and its non-identifying shape, so a reader can still tell what was there. A mask never stands alone as an anonymous `***`. It shows its kind through a kept structural part (`10.*.*.*`, `***@***.com`, `NL****************`) or as a typed token (`<secret>`). Mask length follows one rule:

- When the length of the identifying part differs from person to person or secret to secret, the mask has a fixed length, because the length alone narrows guesses. This covers email parts, phone numbers, secrets and tokens.
- When a standard fixes the length, the mask keeps one `*` per hidden character. The length then reveals nothing beyond the kept part. This covers IP addresses, IBANs (the length is set by the country) and card numbers (the length is set by the card network).

**Sample string.** The same string is used in both outputs.

- JSON and logfmt records: the message, then the other fields as `key=value` in input order. Time and level keys are omitted because they are shown elsewhere. Nested objects and arrays become `{...}` and `[...]`. Numbers, booleans and null appear as written.
- Text records: the message, the rest of the line after the text header (section 4), completed for a category line.
- Masks are applied first, to keys as well as values. A key is masked like free text.
- A key or string value that is then empty or contains a space, `=` or `"` is quoted in logfmt style: `***@***.com=x "tok=<token>"=y`, `key=""`. Quoting follows Go's `strconv.Quote`: `"` and `\` get a backslash, control and other non-printable characters become escapes such as `\n`, `\x1b` and `\u00a0`, and printable non-ASCII characters stay as UTF-8.
- Continuation lines are never part of a sample, except the one that completes a category line.
- A string longer than 200 characters is cut to 197 characters followed by `...`, so it is at most 200 characters including the marker. Characters are counted in runes.

**Masks.** Each kind has exactly one deterministic mask:

| Kind             | Recognised as                                                                                                                                                                                                            | Kept                                                                   | Mask                                                    | Example                                                                           |
| ---------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------- | ------------------------------------------------------- | --------------------------------------------------------------------------------- |
| IPv4             | exactly four dot-separated decimal octets of 0-255, optional `:port`                                                                                                                                                     | first octet, port                                                      | `*` per octet                                           | `10.0.4.17:8080` becomes `10.*.*.*:8080`                                          |
| IPv6             | without brackets and optional `:port`, a valid RFC 4291 address, including `::` compression and embedded IPv4                                                                                                            | first hextet (lowercase, no leading zeros), zone, port in bracket form | `*` per hextet, always all eight groups                 | `[2001:DB8::1]:443` becomes `[2001:*:*:*:*:*:*:*]:443`                            |
| Email            | `local@domain` where the domain has at least one `.`                                                                                                                                                                     | `@`, the last domain label (TLD) in lowercase                          | `***` for the local part and for the rest of the domain | `jane.doe@example.com` becomes `***@***.com`                                      |
| Phone            | `+`, an assigned ITU E.164 country code, then digits with optional single space, `-`, `.` or `()` between them, 8 to 15 digits in total                                                                                  | `+`, country code                                                      | `***`                                                   | `+31 6 1234 5678` becomes `+31***`                                                |
| IBAN             | two capital letters, two check digits and 11 to 30 letters or digits, valid mod-97 checksum, compact or in groups of four                                                                                                | country code, separators                                               | `*` per character                                       | `NL91ABNA0417164300` becomes `NL****************`                                 |
| Card             | 13 to 19 digits, first digit 2 to 6, valid Luhn checksum, compact or in groups split by single spaces or hyphens                                                                                                         | separators                                                             | `*` per digit, including the last four                  | `4111 1111 1111 1111` becomes `**** **** **** ****`                               |
| Auth scheme      | `Bearer ` or `Basic ` (any case) followed by a credential: 8 or more characters of the RFC 7235 token68 set, not only lowercase letters; under an `authorization` key, a scheme word followed by credentials (see notes) | scheme word as written                                                 | `***`                                                   | `Bearer 9f8e7d6c` becomes `Bearer ***`                                            |
| JWT              | three base64url segments joined by `.`, the first two starting with `eyJ`                                                                                                                                                | `eyJ`, dots                                                            | `***` per segment                                       | `eyJhbGci...` becomes `eyJ***.***.***`                                            |
| URL userinfo     | `scheme://user@host` or `scheme://user:pass@host`                                                                                                                                                                        | scheme, `:`, `@`, host, port, path                                     | `***` per part                                          | `https://ci:s3cr3t@git.example.com/x` becomes `https://***:***@git.example.com/x` |
| Opaque token     | 20 or more characters of letters, digits and `+ / _ -` plus up to two trailing `=`, with both letters and digits, and not an identifier (see notes)                                                                      | nothing                                                                | `<token>`                                               | `tok_4eC39HqLyjWDarjtT1zdp7dc` becomes `<token>`                                  |
| Credential value | any value under a credential key that is not an auth scheme or JWT                                                                                                                                                       | nothing                                                                | `<secret>`                                              | `password=hunter2` becomes `password=<secret>`                                    |
| Personal value   | any value under a personal-data key that is not an IP, email, phone, IBAN or card                                                                                                                                        | nothing                                                                | `<personal>`                                            | `billing_address="Main St 1"` becomes `billing_address=<personal>`                |

The typed tokens use the same angle-bracket form as template placeholders. Both read as "a value of this kind was here".

Recognition notes:

- `1.2.3` and `1.2.3.4.5` are not IPv4. A four-part version such as `1.2.3.4` is masked, which is accepted.
- Times such as `12:00:00` are not IPv6.
- Signed numbers such as `+12345678` match the phone shape and are masked, which is accepted.
- The checksums keep order numbers and epoch timestamps from being taken for IBANs or cards. Epoch values start with `1`, so the first-digit rule excludes them.
- Phone, IBAN and card forms may span the spaces and hyphens between their digit groups. Every other kind is matched within one whitespace-separated token, after surrounding punctuation is trimmed.
- When matches overlap, the longest wins. A tie goes to the kind listed first in the table.
- IBAN and card masks keep every separator exactly where the input had it, with one `*` per hidden character. A compact input gives a compact mask: 13 digits become 13 `*`.
- `Basic auth failed` and `Bearer token expired` are not masked, because the following word is not a credential.
- Under a key with the word `authorization`, such as `Authorization` or `Proxy-Authorization`, the first word of the value is the scheme only when it is a known HTTP auth scheme in any case (`Basic`, `Bearer`, `Digest`, `Token`, `Negotiate`, `NTLM`, `OAuth`, `HOBA`, `Mutual`, `SCRAM-SHA-1`, `SCRAM-SHA-256`, `vapid`, `DPoP`, `AWS4-HMAC-SHA256`, `ApiKey`) or is ASCII letters only and at most 20 characters long. A scheme is kept as written and its credentials become `***`: the rest of a field or quoted value, or the next word of an unquoted value in free text. `Authorization: Token abcdef123456` becomes `Authorization: Token ***`. Otherwise, a field or quoted value becomes `<secret>` as a whole, and in free text the first word is the credential and becomes `<secret>` while the text after it is left as is: `Authorization: abcdef123456 retry` becomes `Authorization: <secret> retry`. A one-word value becomes `<secret>`.
- A run containing `/` is an opaque token only when it mixes upper- and lower-case letters, so lowercase routes such as `/api/v1/customers/42/orders` stay visible. Standard base64 uses `/`, so a mixed-case path such as `/Users/Build/x86_64/lib` becomes `<token>`, which is accepted.
- Identifiers stay visible because they are what a reader correlates on. Three forms are exempt from the opaque-token rule:
  - a canonical UUID: 8-4-4-4-12 hex digits, any case
  - a slug: two or more segments of lowercase ASCII letters and digits joined by single `-` or `.`, no segment longer than 16 characters, as in Kubernetes pod names (`web-7f9c8d6b5-x2k4q`)
  - a class name: an optional leading `_`, two or more CamelCase words of one capital and one or more lowercase ASCII letters, then one to three digits at the end (`_OrderSettlementStrategyExecutor2`). Names with acronyms, inner digits or other separators stay `<token>`, because a random token can look like them

  Base64 and hex blobs (upper case, `+ / = _`, or an unseparated hex run) stay `<token>`.

- A URL's host is masked like any other span, so `ssh://git:pw@10.0.4.17:22` becomes `ssh://***:***@10.*.*.*:22`.

**Sensitive keys.** A key is split into words on `_`, `-`, `.`, spaces, camelCase boundaries and letter-digit boundaries (`token2` gives `token` and `2`), and each word is compared case-insensitively with two fixed lists:

- Credential words: `password passwords passphrase passwd pwd pw pass secret token auth authorization cookie session key apikey credential credentials signature private bearer jwt otp cvv ssn`
- Personal-data words: `iban phone mobile email address street postcode postal birth dob passport card`

For example, `api_key`, `apiKey`, `X-Auth-Token`, `session.id`, `user_phone` and `date_of_birth` match. `monkey`, `author` and `cardinality` do not. `name` is not on the list, because it would mask `job_name`, `host_name` and most other useful fields.

Words match whole key words only. `pwm` does not match, while `pw_count` and `pw2` do. Plural forms are listed, not inferred: `passwords` and `credentials` match, but `keys`, `cookies` and `max_tokens` do not.

An anonymous bind parameter is a key that starts with one of the sigils `@`, `$`, `:` or `?`. The sigil counts only at the start of the text, after whitespace, or after one of `( [ { , ; " '`, so times such as `12:00:00` and emails such as `bob@p0` are not binds. Ignoring underscores, the name is at most one ASCII letter followed by one or more digits. `@p0`, `@P1`, `@__p_0`, `$1`, `:1`, `:B1` and `?1` match. `@t`, `@mt`, `@id1` and `@timestamp` do not, and `p0` without a sigil does not. A `?` bind such as `?1=` is never a query value, so its value does not end at `&` or `#`.

Keys are checked on JSON and logfmt fields, on `key=value`, `key: value` and `key => value` pairs inside any message, and on URL query parameters. A value is a URL query value when its key comes right after `?`, or right after `&` with a `?` earlier in the same whitespace-delimited token, even one inside a quoted value. In `"password" => "hunter2"` the value is masked and `=>` is kept.

**Precedence.** For each value:

1. **Credential key** (any credential word, even if a personal-data word also matches): if the whole value is an auth scheme or a JWT, it gets that mask. Otherwise it becomes `<secret>`. For example, `authorization="Bearer 9f8e..."` becomes `authorization="Bearer ***"`, and `auth_ip=10.0.4.17` becomes `auth_ip=<secret>`.
2. **Personal-data key:** if the whole value is one IP, email, phone, IBAN or card, it gets that kind's mask. Otherwise it becomes `<personal>`. For example:
   - `remote_address=10.0.4.17:8080` becomes `remote_address=10.*.*.*:8080`.
   - `email=jane@example.com` becomes `email=***@***.com`.
   - `phone=0612345678` becomes `phone=<personal>`, because it has no country code.
3. **Any other string value, and every message:** each span that matches a kind in the table gets that kind's mask, and the rest is kept. For example, `client_ip=10.0.4.17` becomes `client_ip=10.*.*.*`.

Bind parameter names are personal-data keys, so their values follow rule 2: `@p0='bob@example.com'` becomes `@p0='***@***.com'`, and `@p0='hunter2'` becomes `@p0='<personal>'`.

Empty values, JSON `null` and JSON booleans are kept under any key. They hold nothing to leak, and a line like `password=""` is useful context.

**Kept:** hostnames, paths, routes, numbers and short identifiers, unless a mask applies.

**Safety properties:**

- Masking runs when a sample or template is captured, so only the masked form is held in memory.
- Masks have no randomness and no state. The country-code list and the checksums are static, and the first occurrence is fixed by input order, so samples are deterministic.
- No mask keeps any part of a value that identifies a person, account or secret. The kept parts are the kind's public structure: the first IP octet or hextet, the port, the email TLD, the phone country code, the IBAN country code, separators and auth scheme words.

**Non-guarantee, stated in the docs.** A secret written as a plain short word in free text, such as `logged in with hunter2`, is not recognised. In free text, an unquoted value under a sensitive key ends at the first whitespace, so `password: correct horse battery` masks only `correct`. It also ends before a `,`, `;` or `&` that starts another `key=value` or `key:value` pair, when the value before it has no `=` or `:`. In a URL query value, `&`, `#` and `"` also end it, because a raw `"` is not a URL character. Closing `)`, `]` or `}` at the end of the value can be cut off too, while the net count of their bracket kind over the whole value (closers minus openers) is above zero and a bracket of that kind is still open before the key. Each cut uses up one such open bracket. A `,` or `;` right after the cut closers is left out of the mask with them. Text after such a cut is kept as written, unless a shape mask matches it. A closing delimiter stays visible after the mask: the value never includes a trailing run of `"`, `'`, `,`, `;` and `:` (with any backslashes escaping a final `"`), nor a closer cut by the bracket rule, so `token=abc"}` becomes `token=<secret>"}` and `password=hunter2, retry` becomes `password=<secret>, retry`. Such a character inside the value, as in `password=ab,cd` or `password=ab"cd`, is not a delimiter and is masked with the value, so a secret never partly leaks. A trailing delimiter that is part of the secret leaks at most that one character. Under an `authorization` key, a credential of ASCII letters only and at most 20 characters, as in `Authorization: hunter retry`, is read as a scheme and stays visible. The end rules also apply to an `authorization` value without a scheme. Outside a query, after a scheme, the credential runs to the next whitespace. A bracketed key such as `user[password]=hunter2`, as in Rails and PHP form parameters, is not recognised as a sensitive key. Class names that contain a credential word, such as `c.e.s.web.AuthController`, are still masked. A sensitive word anywhere in a dotted key, logger names included, masks the value, so `com.example.shop.auth.LoginListener : Login rejected` masks the first message word. Named binds without a sigil, such as `param_1=hunter2`, are not recognised. digest reduces exposure but is not a data-loss-prevention tool.

## 7. Facts

All facts are aggregated across every source as one input.

1. **Input summary:** lines read, records, continuation lines, records per format, unrecognized records, truncated lines.
2. **Level counts:** all seven buckets are always present.
3. **Time:** earliest and latest timestamp across all sources (min and max, not first and last line, because merged streams are out of order). Also the span, timed records per minute over the span, and the count of untimed records. The rate is computed exactly from the record count and the millisecond span, then rounded to one decimal, half away from zero. Time is absent when no record has a timestamp. The rate is absent when the span is zero.
4. **Problem groups** (section 5): count, template, sample, first and last location (source and line), and earliest and latest timestamp of the group's timed records.
5. **Per-source breakdown,** only when more than one source is given: for each source in argument order, its path as given, lines, records and level counts.

## 8. Human output

The output is printed to stdout in a fixed 80-column layout that never depends on the terminal width.

**Order.** Detail comes first and totals last:

1. Problem groups by level: FATAL, ERROR, WARN. A level with no records is left out.
2. The sources table, only with more than one source.
3. Summary rows.
4. Notes.
5. Read time, as the last line: `read and parsed N file in M ms`.

Exactly one blank line comes before each level, the sources table, the summary rows, the notes and the read time line, except at the very start of the output. There are no other blank lines.

**Read time.** N is the number of sources, so stdin counts as one. The word is `files` when N is not 1. M is the wall time spent reading and parsing, in whole milliseconds, truncated. A run under one millisecond shows `0 ms`. For stdin, M includes time spent waiting on the upstream producer. M covers reading and parsing only, and excludes opening files and rendering. The line is printed only when there are records.

**Layout rules:**

- digest wraps samples itself, on spaces, with a hanging indent. A group's first row, which holds the template, is never wrapped. Width is counted in runes. A run of spaces prints as one space, so spaces inside a quoted sample value can collapse. JSON keeps the exact text.
- Layout never splits or cuts a token or a path, so each stays whole for copying, searching and clicking. A token or location wider than the space left gets a row of its own, and only such a row, or a group's first row, may pass column 80. A cross-source location range such as `a.log:92 → b.log:105` counts as one location.
- No line ends in a space. An empty template or sample leaves only the count or `e.g.` on its row.
- Variable-length content goes last on a line.
- Summary labels are lowercase with a colon, and values start at column 10. Level headers are uppercase.
- Numbers are plain digits with no separators. Counts are right-aligned, and rates have one decimal.
- A count agrees with its noun everywhere: `1 record`, `1 group`, `1 in 1 line`, `1 continuation line`, `1 line longer than 1 MiB was cut`. The unit `records/min` is always plural.
- A span shows the largest non-zero unit, followed by the next smaller unit only when that is non-zero (`42s`, `9m 59s`, `2h 14m`, `2h`, `3d 4h`). Smaller units are dropped, not rounded. Under one second it is shown as `0.874s`, and a zero span as `0s`.
- Group rows show times as `HH:MM:SS.mmm` when the input's earliest and latest timestamps share a UTC date, and as full RFC 3339 with `Z` otherwise. The `time:` row always uses full RFC 3339 with `Z`.
- Ranges use `→`. A range whose first and last values are equal shows one value. This applies to group time windows, the `time:` row and locations.
- A location is written as `path:line`:
  - Within one source: `logs/web.log:3591 → 4402`.
  - Across sources: `logs/web.log:12 → logs/worker.log:88`.
  - On stdin: `-:812`.

**Templates** longer than 200 runes are cut in human output only, the same way as samples: 197 runes followed by `...`. JSON keeps the full template, up to 1 KiB. Samples are cut once when captured (section 6), so both outputs show the same sample.

**Group block:**

```
<LEVEL>  <count>  <first location>  <template>
            <time window>  <first → last location>
            e.g. <sample>
```

- The first row of a group stands alone, so a single `grep` hit keeps its level, count, location and template. It starts with the level word in uppercase, padded to 5, then the count, the first location as `path:line`, and the template.
- The first row is never wrapped, so a long path or template stays on one row, which may pass column 80. Templates are cut at 200 runes (see above).
- The time window row, the location row and the sample start under the first location. The detail rows wrap as before, at 80 columns.
- The count column is as wide as the widest count among the group rows shown, across all levels. Level header totals and groups hidden behind `+N more` do not widen it. The first location starts at column 5 + 2 + width + 2.
- The time window column has one fixed width for the whole output: 27 for short times, 51 for full timestamps. A single time is padded so the locations line up. If the row would go past 80 columns, the location moves to its own row at the same indent. A group with no timestamps has no time window; its row holds only the location.
- `e.g.` marks the sample. Wrapped sample lines are indented 5 further.
- Within a level, groups are sorted by count descending, then by first location. There are no blank lines between groups and one blank line between levels.
- At most 10 groups are shown per level. If there are more, a line such as `+4 more groups (9 records), see --json` follows at the first location column.
- The level header has the form `ERROR  214 records, 2 groups`, with the singular `1 record` and `1 group` where they apply.

**Single file:**

```
$ dg logs/web.log
FATAL  1 record, 1 group
FATAL    1  logs/web.log:5977  connection pool exhausted, shutting down
            12:09:58.311                 logs/web.log:5977
            e.g. connection pool exhausted, shutting down pool=primary max_conns=50

ERROR  214 records, 2 groups
ERROR  198  logs/web.log:3591  upstream timeout after <num>
            12:06:00.104 → 12:06:59.877  logs/web.log:3591 → 4402
            e.g. upstream timeout after 5000ms route=/api/orders method=GET
                 upstream=10.*.*.*:8080 api_key=<secret> user=***@***.com
                 attempt=3
ERROR   16  logs/web.log:722  payment declined for order <id>: <str>
            12:01:13.020 → 12:09:41.556  logs/web.log:722 → 5810
            e.g. payment declined for order ord_7f3k2m9q: "card expired"
                 client_ip=203.*.*.* authorization="Bearer ***"
                 iban=NL**************** amount=49.90

WARN  37 records, 2 groups
WARN    31  logs/web.log:3  slow request
            12:00:04.881 → 12:09:52.300  logs/web.log:3 → 5933
            e.g. slow request route=/api/search duration_ms=1840 status=200
WARN     6  logs/web.log:1310  slow query took <num>
            12:02:10.007 → 12:08:44.912  logs/web.log:1310 → 5264
            e.g. slow query took 2.4s table=orders rows=18211

records:  6012 in 6012 lines
formats:  json 6012  logfmt 0  text 0
levels:   fatal 1  error 214  warn 37  info 5760  debug 0  trace 0  none 0
time:     2026-03-01T12:00:00.000Z → 2026-03-01T12:09:59.874Z
          span 9m 59s, 601.3 records/min, 0 untimed

read and parsed 1 file in 12 ms
```

**Several files.** The sources table is added before `records:`. Each source's path is on its own row at column 2, directly above its counts, so the count columns fit in 80 columns whatever the path length:

```
sources:
  lines  records  fatal  error  warn  info  debug  trace  none
  logs/web.log
   6012     6012      1    214    37  5760      0      0     0
  logs/worker.log
   2380     2380      0     41   112  2227      0      0     0
```

**Other states:**

- The `records:` row adds `, 36 continuation lines` only when there are any.
- `notes:` appears only when one of these is non-zero. Notes use the summary layout: the label `notes:` on the first row, and each note on its own row at column 10, in this order:
  - `24 unrecognized records (no timestamp or level)`
  - `2 lines longer than 1 MiB were cut`
  - `group limit of 10000 reached, 512 records not grouped`
- With no timestamps at all, the row reads `time:     no timestamps`.
- When there are no groups to show, the line `no warn, error or fatal records` replaces them, then the summary follows. With `--level error` the line reads `no error or fatal records`, and with `--level fatal` it reads `no fatal records`.
- When there are no records, the only output is `no records (0 lines read)`, with no read time line.

**Escaping.** Control characters in templates, samples and paths are escaped as `\x1b`, `\t`, `\r` and so on. Bidi controls, such as U+202A-U+202E, U+2066-U+2069, U+200E, U+200F and U+061C, and the line and paragraph separators U+2028 and U+2029 are escaped too. Escaped runes above U+00FF are written as `\uXXXX`, such as `\u202e`. A log cannot inject terminal escape sequences, reorder text or break lines.

**Color** follows spine's `term` decision (`--no-color`, `NO_COLOR`, non-terminals). It uses only the 16 base ANSI colors, with no backgrounds:

- In a level header and at the start of a group row only the level word is colored: FATAL bold red, ERROR red, WARN yellow.
- In the levels row and the seven level columns of the sources table, non-zero fatal and error counts are red, non-zero warn counts are yellow, and zero counts are dim. The other columns are not colored.
- `e.g.` is dim. In templates and samples, every `*` run and every angle-bracket placeholder or typed token (`<num>`, `<secret>` and so on) is dim, whether it came from a mask or from the log itself.
- Everything else uses the default color. There is no green on stdout.
- On stderr, only progress is colored, in spine's `term` style under the same decision: cyan spinner and bar, green `✓`, red `✗`. Error, `fail:` and hint lines are never colored.

**Accessibility:**

- Color is never the only signal. Levels are uppercase words, counts have labels, and masks and placeholders are literal text.
- stdout uses only red and yellow. Progress shows green `✓` and red `✗` only as alternative outcomes of one task, and the glyph and wording carry the meaning.
- Dim is used only for elements that should recede.
- Structural rows fit in 80 columns.
- There are no box-drawing characters. The only non-ASCII character on stdout is `→`. Progress on stderr also uses spine's braille spinner and bar glyphs, `✓` and `✗`.
- Locations are clickable `path:line`.

## 9. JSON output

With `--json`, digest writes one compact JSON document on one line, ending with `\n`. `<`, `>` and `&` are written as is, not as `<`-style escapes, so placeholders such as `<num>` stay readable.

```
{
  "input":   { "lines", "records", "continuations", "unrecognized", "truncated", "binary",
               "formats": { "json", "logfmt", "text" } },
  "sources": [ { "path", "lines", "records", "levels": { seven keys } } ],
  "levels":  { "fatal", "error", "warn", "info", "debug", "trace", "none" },
  "time":    null | { "earliest", "latest", "span_seconds", "per_minute", "untimed" },
  "groups":  [ { "level", "template", "count", "sample",
                 "first": { "source", "line" }, "last": { "source", "line" },
                 "earliest", "latest" } ],
  "groups_capped": bool,
  "ungrouped": int
}
```

- `sources` is empty with a single source. Otherwise it lists every source in argument order.
- `input.binary` is `true` when any source holds a NUL byte or starts with the signature of a gzip, zip, zstd or bzip2 file. It tells a compressed file from a clean log. UTF-16 text and logs padded with NUL bytes set it too. The exit code does not change.
- `levels` always has all seven keys, in the order shown.
- `time.earliest` and `time.latest` are UTC RFC 3339 with exactly three fractional digits. `span_seconds` has millisecond precision. `per_minute` has one decimal and is `null` when the span is zero.
- `groups` is one flat list of all groups, across levels and without a top-10 limit (only `--level` removes groups below its level, and every other field keeps its totals), sorted by count descending and then by first location (argument order, then line). Human output splits the same groups by level.
- In each group, `template` is the full template up to 1 KiB. `earliest` and `latest` are `null` when the group has no timed records.
- Paths appear as given, and stdin is `-`. Samples and paths are not control-escaped, because JSON escaping covers them.
- Keys are snake_case and always present. Within a major version, keys are only added, never renamed, removed or retyped.
- There is no timing field. The read time line (section 8) is human output only.

## 10. Determinism

Determinism is a release gate:

- The same input bytes and the same arguments produce byte-identical stdout on Linux, macOS and Windows, except for the milliseconds in the read time line of the human output. The result does not depend on time zone, locale, read chunk size or CPU count.
- Every timestamp is shown in UTC.
- A path appears exactly as it was passed. It is never cleaned, made absolute or converted between separators.
- Apart from the milliseconds in the read time line, output never contains the current time, processing duration, the working directory, resolved paths or host details.
- stdout ends with a single `\n` on every OS.

## 11. Performance and safety

**Memory, hard limits:**

- Lines longer than 1 MiB are cut at 1 MiB, the rest of the line is discarded, and the line counts as truncated.
- There are at most 10,000 distinct groups. Once the limit is reached, records that would start a new group are counted in `ungrouped`, and `groups_capped` is true. Existing groups keep counting.
- Within these limits, peak heap stays under 64 MiB for any input size.

**Throughput** is tracked with a Go benchmark per format. It is not a CI gate.

**Safety:**

- The bare command makes no network calls. Only spine's `check` and `upgrade` do.
- digest reads only stdin and the paths it is given. It writes only to stdout and stderr, and it runs no other program.
- Output contains counts, levels, timestamps, locations, templates and redacted samples.

## 12. Required spine changes

Today spine owns bare `digest`: it prints help, or the version with `--version`. Commands take a fixed number of positionals. The changes below are additive, and every new behaviour applies only when a tool sets a default action.

1. **Default action.** A new entry point next to `spine.Run` takes the tool's default command, with its summary, flags, args and run function. `Run` keeps its signature. With a default set, the root runs the default, takes its args, and adds its flags to the root-only flags next to `--version`. `--version` and `-h` still win when paths are given too.
2. **Variadic last positional.** `cli.Arg` gains a variadic marker, which `validate` allows only on the last arg. The marker turns off the too-many-args check. `Context.Args()` already returns every positional.
3. **Positional fallback.** When the root declares args, a first positional that matches no command becomes a root positional instead of `unknown command`. Only the first positional can select a command. Because no command is selected, the parser keeps the root flag scope, so root-only flags still work after positionals (`dg app.log --fail-on error`). The existing rule still applies: a root-only flag given together with a command is rejected.
4. **`--` ends command selection.** When the root declares args, tokens after `--` are always root positionals.
5. **Help.**
   - With a default set, the root usage shows two lines: `digest [flags] [path...]` and `digest <command> [flags]`.
   - `argLabel` adds `...` to a variadic arg (`[path...]`).
   - The existing root help already lists root arguments and flags.
6. **Command names.** `cli.Context` exposes the names of the root's commands, including `help`, so a default action can suggest a command for a likely typo.

Nothing else changes in spine:

- digest reads stdin itself, so `spine.Env` needs no stdin field.
- digest writes multi-line error output and the `fail:` line to stderr itself, then returns `cli.ExitError` with code 2 or 1. The `ExitError` doc comment should be widened to say it suits any outcome whose message the command has already printed.

**Compatibility.** pin and explore call `spine.Run` without a default and pin their own spine pseudo-version. Their parsing, help output and exit codes stay unchanged, and nothing forces them to bump. The change touches neither the dev CLI output nor the `spine.json` schema, so `Contract` in `internal/devcmd` stays the same.

**Sequencing:**

1. Make the spine change, with table-driven tests covering the invocation table in section 3 and a regression test without a default. Merge it to spine main.
2. spine is consumed by pseudo-version, so the merge commit is the release. Its CI must be green.
3. In one commit, digest bumps `go.mod` to that pseudo-version and updates the reusable-workflow SHA pins and the spine-generated files to the same commit.
4. Implement digest against the new entry point.

## 13. Example projects and verification

**Native examples.** `examples/<lang>/` holds a real program per language that logs through the stacks people use. Each has a Dockerfile, with base images pinned by digest, dependencies from lockfiles and a non-root user, and a `stacks` file with one stack name per line. The image entrypoint takes a stack name and writes that stack's log. A stack named `*-crash` must exit non-zero.

| Language | Stacks                                                                                                                   |
| -------- | ------------------------------------------------------------------------------------------------------------------------ |
| node     | `console`, `console-crash`, `pino`, `winston`, `winston-simple`, `custom`                                                |
| python   | `basic`, `cookbook`, `basic-crash`, `structlog-json`, `structlog-console`, `json-logger`, `uvicorn`, `custom`            |
| dotnet   | `console`, `console-singleline`, `console-json`, `systemd`, `serilog-console`, `serilog-clef`, `console-crash`, `custom` |
| java     | `spring-boot`, `spring-logstash`, `spring-ecs`, `jul`, `log4j2`, `java-crash`, `custom`                                  |
| go       | `log`, `slog-text`, `slog-json`, `zap`, `zerolog`, `logrus`, `custom`, `panic-crash`                                     |

- **Capture.** `scripts/capture-examples.sh [-o DIR] [lang...]` builds each image and runs every stack sandboxed: `--init --network none --read-only --tmpfs /tmp --cap-drop ALL --security-opt no-new-privileges`, with `TZ=UTC` and a timeout of `CAPTURE_TIMEOUT` seconds (default 120). It writes `test/examples/testdata/native/<lang>-<stack>.log`, or to `DIR`. It needs Docker.
- **Goldens.** The captured logs are committed with full goldens, `<lang>-<stack>.expected.txt` and `.expected.json`. `TestNativeGoldens` runs digest on each committed log and compares byte for byte. Regenerate with `go test ./test/examples -run TestNativeGoldens -update` and review the diff.
- **Shape check.** `scripts/check-examples.sh` recaptures into a temp dir and runs `TestNativeShape` with `-native-dir`. It compares only the input counts, formats, levels and the level, template and count of each group, so times never cause drift. `.github/workflows/examples.yml` runs it on changes to `examples/`, `scripts/`, `internal/`, `test/examples/`, `go.mod` and on manual dispatch. Normal CI needs only Go.
- **Custom formatters.** The `custom` stack of each language uses a hand-written formatter and shows where the built-in rules stop. The logger prefix stays in the message and template: python `orders.payments | msg`, java `orders.payments|msg`, node `orders: msg`, go `payments > msg` and dotnet `Orders.Api: msg`. Levels and times are still read.

**Generators.** The rest of this section covers the Go generators, called examples below. Each realistic scenario has one standalone program in `digest/test/generators/<name>/`. Each is a single stdlib-only `main.go` that imports neither digest nor the other examples. The fact bookkeeping is deliberately repeated in each one: a shared helper would corrupt every ground truth the same way and hide its own bugs.

| Example          | Format                                      | Real-mode scenario                                                                                                                                                                                                                                                                                                                                                                                                     |
| ---------------- | ------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `web-json`       | JSON, slog-shaped, some pino numeric levels | 10 minutes of requests: info access lines, two slow-request warn templates, a burst of one upstream-timeout error template in minute 7, one fatal. Fields include `api_key`, a Bearer `authorization`, a user email, a `phone` with country code, an `iban`, a card number in a message, client IPs in IPv4 and IPv6, a `remote_address` with port, a `billing_address`, and a `version=1.2.3` that must stay visible. |
| `worker-logfmt`  | logfmt                                      | Job processing with retries as warn, one failing job type as error, quoted values with spaces, a `token=` field, and timestamps slightly out of order from concurrent workers.                                                                                                                                                                                                                                         |
| `legacy-text`    | text, CRLF                                  | `2026-03-01 12:00:00,123 [main] LEVEL` lines and other header shapes (a `[12-3]` lead, `/` dates, a `-` separator after the level), Java stack traces with an unindented exception line and indented frames, level-less banner lines, `error:`-style lines, a URL with userinfo.                                                                                                                                       |
| `mixed`          | all three, interleaved                      | UTF-8 BOM, malformed JSON, invalid UTF-8, blank lines, an indented first line, untimed records, a JWT in a message, JSON and logfmt lines behind a `kubectl`-style or container-runtime timestamp prefix.                                                                                                                                                                                                              |
| `node-pino`      | JSON, text crash trace                      | An Express service on pino with pino-http: `request completed` and `request errored` lines with nested `req`, `res` and `err` objects, app lines with a user email and a card number in a message, one fatal, then the stderr of an uncaught exception: `file:line`, the indented source and caret lines, `Error: message`, indented frames and the `Node.js v22` trailer.                                             |
| `dotnet-console` | text, .NET console                          | An ASP.NET Core service on the default console logger, with category lines: Kestrel and hosting lifetime lines, `dbug` lines, EF Core `Executed DbCommand` with sensitive data logging on (an email in the parameters, the SQL as continuation lines), `warn` for slow requests, `fail` with an indented exception and an inner exception, one `crit`.                                                                 |
| `python-logging` | text, Python                                | A web app on stdlib logging with the cookbook format `asctime - name - LEVEL - message`: request lines, a `token=` and an IBAN in messages, `logger.exception` with an unindented `Traceback` header, indented frames and caret lines, a final exception line, and one chained exception.                                                                                                                              |
| `java-spring`    | text, Spring Boot                           | A Spring Boot 3 service on the default console pattern: startup lines, padded threads and loggers, `WARN` for retries, `ERROR` from the dispatcher servlet followed by a blank line, an unindented exception line, tab-indented frames, `Caused by:` and `... N common frames omitted`, a database URL with userinfo, a `password=` in a message, and a graceful shutdown.                                             |

**Ecosystem examples.** `node-pino`, `dotnet-console`, `python-logging` and `java-spring` are Go programs that write the bytes the named stacks write with their defaults, so CI needs no Node.js, .NET, Python or Java toolchain. Each line shape they write appears in the section 4 tables. An application writes one format, so an ecosystem example has variants, each one stack of its ecosystem:

| Example          | Variant 0 (real mode)                                          | Variant 1                                                                                  | Variant 2                                                                            |
| ---------------- | -------------------------------------------------------------- | ------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------ |
| `node-pino`      | pino with pino-http, then an uncaught exception                | winston with `timestamp()`, `errors({ stack: true })` and `json()`, including `http` lines |                                                                                      |
| `dotnet-console` | console logger, two-line layout, no timestamp                  | console logger, single-line layout, `yyyy-MM-dd HH:mm:ss.fff ` UTC timestamp               | Serilog `CompactJsonFormatter` with an `@x` exception                                |
| `python-logging` | stdlib logging, cookbook format, `logger.exception` tracebacks | structlog JSON with `event`, `level`, ISO `timestamp` and an `exception` string            | gunicorn with uvicorn workers: gunicorn's error log and uvicorn's `INFO:     ` lines |
| `java-spring`    | Spring Boot 3 default console pattern                          | logback without configuration: `HH:mm:ss.SSS [thread] LEVEL logger -- message`             | Spring Boot structured logging in the `logstash` format                              |

Real mode writes variant 0. In random mode the variant is the seed modulo the number of variants, and the rest of the run is drawn as for the other examples. The fixed seed table covers every variant of every example.

The examples are part of the digest module, so `go vet ./...` and `go test ./...` in CI compile and check them. Release builds only the root main package, so the examples never reach an archive, npm or Homebrew.

**Modes.** Both modes write the log to stdout. With a truth option, they also write the expected facts to a given file.

- **Real:** a fixed script with a synthetic clock starting at `2026-03-01T12:00:00Z` and no randomness. Its output is byte-stable across Go versions and operating systems.
- **Random:** a seed drives a `math/rand/v2` PCG source. The seed decides the templates, the level mix, the span, burst windows, out-of-order jitter, the line count and where fake secrets and IPs appear. Truth is written in the same run, so it never depends on the generator being stable across Go versions.

**Ground truth by construction.** Each message comes from a known template with typed slots. The plain slots are `num`, `id`, `ip` and `str`. There is one sensitive slot per mask kind in section 6: `email`, `phone`, `iban`, `card`, `auth`, `jwt`, `userinfo`, `token`, `secret` and `personal`. A slot is filled only with a value of its type.

- The example builds each sensitive value from known parts, such as an IBAN from a chosen country code, or a phone number from a chosen country code. It computes valid checksums for IBANs and cards. It writes the expected mask from those parts using the section 6 table, without parsing the generated value.
- Plain slot values never match a mask kind. Random mode draws a new value when one does.
- The expected template is the template itself, following the step order in section 5: `ip` slots as `<ip>`, sensitive slots in the message as their kind placeholders, and path segments placeholdered one by one.
- The expected sample is the first occurrence, with fields rendered in the sample-string format. Values under sensitive keys follow the precedence in section 6: `secret` and `personal` slots become `<secret>` and `<personal>`, and an IP under `remote_address` gets the IPv4 or IPv6 mask.
- Truth uses the `--json` schema exactly, with source `-`. Verification is "decode both, compare equal".

**Verification.** A Go test, `digest/test/examples/examples_test.go`, runs as part of `go test ./...`. No script and no CI change are needed. It:

1. Builds the digest binary and each example into a temp dir, adding `.exe` on Windows.
2. **Real mode, per example:** pipes the example's stdout into digest's stdin twice, once for human output and once with `--json`.
   - It compares the human output byte for byte with `test/examples/testdata/<name>/expected.txt`, after replacing only the milliseconds in the read time line with `<ms>`. The golden stores `read and parsed 1 file in <ms> ms`, so the file count is still checked. It compares the JSON byte for byte with `expected.json`.
   - It checks that the decoded JSON equals the example's truth, so regenerating the goldens cannot quietly accept wrong facts.
   - Goldens change only through `go test ./test/examples -update`, and the diff is reviewed.
3. **Random mode, per example:** runs a fixed seed table and compares digest's JSON with the truth. Nothing is committed.
4. **Multiple files:** writes the real output of two examples to temp files and runs digest on both relative paths. It compares the human output with `test/examples/testdata/multi.txt` after the same `<ms>` replacement, where the golden stores `read and parsed 2 files in <ms> ms`. It compares the JSON with `multi.json`. This covers aggregation, the sources table and path printing.
5. **Exit codes and messages:** checks exit codes 1 and 2 and the stderr messages of section 3 through the real binary.

The edge rules are covered by table-driven unit tests with inline input, inside digest:

- Line limit, group cap, BOM and CRLF.
- Epoch magnitude, length and the accepted time range.
- Text headers: leads, stamp shapes, groups, fillers, level shapes, the dropped separator, and bare level words on lines without a stamp. Every text record's message is a suffix of its line.
- The `@` and `event` keys, the absent `@l`, and the short level names that count only before `:`.
- Category lines: the completed message, the continuation count, later continuation lines, a category line without a continuation, and the same facts as the single-line layout.
- Exception lines: each of the ten shapes, the traceback state, the Node.js source, caret and error lines, an exception line with no previous record, an exception line as the first continuation of a category line, and the lines that stay records.
- Records that an exception starts: the level and message of each, the lines that join them, and the guard lines that stay records.
- The java.util.logging layout: the pair of lines, each level name, and the lines after a stamp line that do not complete it.
- The `log` object and `log` string, and `silly`.
- Every row of the section 4 tables.
- Timestamp prefixes: the stream tag, JSON and logfmt payloads, which time wins, the format count, and the lines that stay text.
- Each template rule and each mask kind, including the IPv4 and IPv6 boundaries, checksum and first-digit rejects, overlap resolution and key precedence.
- The same record in all three formats giving the same facts.
- Wrapping and column layout.

`digest/.gitattributes` marks `test/examples/testdata/**` as `-text`, so Windows checkouts keep the goldens byte-exact. Generator logs are not committed, because the generators regenerate them. The native logs under `test/examples/testdata/native/` are committed, because they come from Docker captures.

## 14. Non-goals for v1

- Follow or tail mode, or a live-updating summary.
- Glob expansion by digest. The shell does it.
- Compressed input.
- User-defined formats, regex patterns or a query language. Custom formatters keep their logger prefix in the message and template (section 13).
- Levels on plain `console.log` and Go `log` lines. They have none, so the level is `none`.
- Category and event id in .NET's default console output. `Category[EventId]` stays in the message.
- Filtering by level, time window or field.
- Spike or anomaly detection, time histograms.
- Field statistics such as top services, hosts or value cardinality.
- Multi-line records other than indented continuations, category lines, the java.util.logging layout and the exception lines of section 4: pretty-printed JSON as one JSON record (only its closing lines join the record before them), Python exception notes and multi-line exception messages. Each such line is its own record.
- Scope lines of .NET's console logger. With scopes on, the `=>` scope line completes a category line instead of the message.
- Level names other than those in section 4.
- Access-log formats and syslog timestamps without a year. A clock stamp never gives a time (section 4).
- Single-letter levels, and level names glued to other text, such as `E1120` or `##[error]`.
- JSON or logfmt after a prefix without a stamp, such as `api-1 | {...}`. Joining partial lines, such as container-runtime `P` lines. Reading a plain-text payload behind a stream tag as its own header.
- Unredacted output, or flags to show more groups or hide samples.
- Count thresholds for `--fail-on`.
- Network access, file writes, remote destinations.

## 15. Acceptance criteria

**Input**

- Given a JSON, a logfmt and a text line carrying the same level, time and message, digest produces the same facts for each, apart from `input.formats`.
- Given a CRLF file and its LF copy, digest produces the same output, apart from the milliseconds in the read time line.
- Given an indented stack trace after an error line, it counts as continuations, and the error group count is 1.
- Given a 2 MiB line, it is cut, counted as truncated, and the run succeeds.
- Without a timestamp, `Alert sent to ops` is `none` and `Error response from daemon` is error.
- `[12-3] 2026-03-01T13:00:00.000+01:00 INFO - [Indexer] built` is an info record at `2026-03-01T12:00:00Z` with message `[Indexer] built`, and `[NODE-TANTIVY] indexing started` is an untimed `none` record.
- `12:00:00.123 [main] WARN c.e.Demo - slow` is an untimed warn record.
- `- Error handling improved`, `Deadline 2026-03-01T12:00:00Z passed` and `2026-03-01T12:00:00Z user error count 3` are `none`, and only the last one is timed.
- `2026/03/01 12:00:00`, `2026-03-01 13:00:00 +0100` and `2026-03-01 12:00:00 UTC` give the same time in JSON, logfmt and text.
- `VERBOSE` is trace in every format, and `PRINT` is `none`.
- `fail: Shop.Api.Orders[0]` followed by `      Order 42 failed` is one untimed error record with message `Shop.Api.Orders[0] Order 42 failed` and one continuation line. `fail: Shop.Api.Orders[0] Order 42 failed` gives the same facts, apart from the continuation count.
- `dbug:` and `trce:` lines are debug and trace, and `FAIL src/cart.test.ts` and `{"level":"fail"}` are `none`.
- `{"@t":"2026-03-01T12:00:00.1234567Z","@mt":"Order {OrderId} placed"}` is an info record at `2026-03-01T12:00:00.123Z` with message `Order {OrderId} placed`, and the same line with `"@l":"Error"` is an error record.
- `{"event":"payment failed","level":"error"}` is an error record with message `payment failed`.
- `{"log":{"level":"ERROR"},"message":"x"}` is an error record, `{"log":"x"}` is `none`, and `{"level":"silly"}` is trace.
- A `logger.exception` line followed by `Traceback (most recent call last):`, indented frames and carets, `ValueError: x`, a blank line, `During handling of the above exception, another exception occurred:`, a second traceback and `RuntimeError: y` is one error record, and every other line is a continuation.
- A Spring Boot `ERROR` line followed by a blank line, `java.net.SocketTimeoutException: Read timed out`, tab-indented frames, `Caused by: java.io.IOException: reset` and `	... 52 common frames omitted` is one error record.
- An info record followed by a Node.js crash (`/app/src/server.js:42`, the source and caret lines, a blank line, `Error: boom`, indented frames and `Node.js v22.12.0`) gives the info record and one fatal record with message `boom`, and no other records. `TypeError: x` there is a fatal record with message `TypeError: x`.
- `ValueError: x` without a traceback header before it and `Caused by: flaky network` are records of their own.
- After an info record, `TypeError: x` is an error record, and after an error record it joins that record.
- A warning record followed by `Traceback (most recent call last):`, indented frames and `ValueError: x` gives the warning record and one error record with message `ValueError: x`, and the same traceback after an error record is part of that record.
- `Caused by: IOException: x` after an error record is a continuation line.
- `Exception in thread "main" java.lang.IllegalStateException: no`, then tab-indented frames and a `Caused by:` line, is one fatal record with message `java.lang.IllegalStateException: no`. For the thread `worker-1` the record is error.
- `Unhandled exception. System.InvalidOperationException: bad` and its indented lines are one fatal record with message `System.InvalidOperationException: bad`.
- A record, indented lines and then `}` are one record with the `}` line as a continuation line.
- `panic: runtime error: invalid memory address`, `[signal SIGSEGV: segmentation violation code=0x1 addr=0x8 pc=0x2c7590]`, a blank line, `goroutine 1 [running]:`, call lines, their tab-indented source lines and `exit status 2` are one fatal record with message `runtime error: invalid memory address`.
- `Mar 01, 2026 12:00:00 PM orders.Story start` followed by `INFO: starting` is one info record at `2026-03-01T12:00:00Z` with message `starting` and one continuation line.
- `2026-03-01T12:00:00.123456789Z {"level":"error","msg":"db timeout"}` and the same line with `stdout F ` after the timestamp are JSON error records at `2026-03-01T12:00:00.123Z` with message `db timeout`, counted under `json`.
- `2026-03-01T12:00:05Z {"time":"2026-03-01T12:00:00Z","msg":"x"}` is at `2026-03-01T12:00:00Z`, and `2026-03-01T12:00:05Z {"msg":"x"}` is at `2026-03-01T12:00:05Z`.
- `2026-03-01T12:00:00Z level=warn msg=x` is a logfmt warn record.
- `2026-03-01T12:00:00Z got {"msg":"x"}`, `2026-03-01T12:00:00Z user=bob action=login` and `2026-03-01T12:00:00Z ERROR {"msg":"x"}` are text records.
- `{"time":0,"level":"error","msg":"x"}` is an untimed error record.

**CLI**

- `dg a.log b.log` and `cat a.log | dg - b.log` produce the same facts, apart from the source names.
- `dg version` runs the built-in, while `dg -- version` and `dg ./version` read the file.
- `dg app.log --fail-on error` and `dg --fail-on error app.log` behave the same.
- Given two missing paths, digest prints both errors, exits 2 and writes nothing to stdout.
- `dg chekc` prints `error: chekc: no such file` and `Did you mean 'digest check'?`, and exits 2.
- Given `--fail-on error` and one error record, the summary goes to stdout, `fail: 1 record at or above error (--fail-on error)` goes to stderr, and the exit code is 1. Without the flag the exit code is 0.

**Output**

- Given the same input and arguments on Linux, macOS and Windows, stdout is byte-identical, apart from the milliseconds in the read time line.
- Given 14 error groups, human output shows 10 and `+4 more groups (...)`, and JSON lists all 14.
- No human output line is longer than 80 runes, except a row holding one token or location, including a cross-source location range, wider than the space left for it.
- Given two sources with paths of 30 runes, every sources table row fits in 80 runes.

**Redaction**

- `password=hunter2` becomes `password=<secret>`, and `auth_ip=10.0.4.17` becomes `auth_ip=<secret>`.
- `client_ip=10.0.4.17:8080` and `remote_address=10.0.4.17:8080` become `10.*.*.*:8080`.
- `billing_address="Main St 1"` becomes `<personal>`.
- `[2001:DB8::1]:443` becomes `[2001:*:*:*:*:*:*:*]:443`.
- `jane.doe@example.com` becomes `***@***.com` in samples and `<email>` in templates.
- `pod=web-7f9c8d6b5-x2k4q` and a UUID stay visible in samples, and `Basic auth failed` is unchanged.
- `/api/v1/users/42` gives the template `/api/v1/users/<num>`.
- `NL91ABNA0417164300` becomes `NL****************`, and `+31 6 1234 5678` becomes `+31***`.
- `4111 1111 1111 1111` becomes `**** **** **** ****`. A 13-digit epoch-millisecond value is unchanged.
- `Bearer eyJ...` becomes `Bearer ***`, and a bare JWT becomes `eyJ***.***.***`.
- `Authorization: Token abcdef123456` in a message becomes `Authorization: Token ***`, and `Authorization: abcdef123456 retry` becomes `Authorization: <secret> retry`.
- `version=1.2.3` and `password=""` are unchanged.
- No sample or template in any example's output contains a sensitive slot's original value.

**Examples**

- Each example in real mode matches its goldens and its truth on all three operating systems.
- Each fixed random seed matches its truth, and the seeds cover every variant of every example.
- The four ecosystem examples build and run with only the Go toolchain.

## 16. Open questions

None.
