---
name: digest
description: Summarizes large logs (JSON, logfmt or plain text) into level counts, time span and repeated warn/error groups with path:line samples. Use before reading a big log, when triaging failures, or to gate CI on error levels.
license: Apache-2.0
compatibility: Requires the digest CLI (brew install scoutbin/tap/digest or npm install -g @scoutbin/digest).
---

Run `digest --json <file...>` (or pipe into `digest --json`) and reason over the problem groups before opening raw lines; jump to a group's `path:line` for detail. Add `--level error` to cut warn noise: only error and fatal groups are listed, and the level counts stay complete.

Gate with `digest --fail-on error <file>`: exit 1 means records at or above the level, 2 is a usage or read error. The summary is on stdout, diagnostics on stderr.

For a quick check, `digest --oneline <file>` prints one line that starts with `fatal`, `error`, `warn` or `ok`, followed by the counts and the most frequent group of the highest level. Add `--json` to get it as an object with a `status` field.
