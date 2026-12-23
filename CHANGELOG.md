# Changelog

## v0.0.1-alpha.3 - 2026-12-23

add dotnet, rust and typescript sdks and ship the dotnet sdk as a nupkg release asset, report binary input as input.binary, ignore ansi color codes, keep class names that end in a digit

- feat: report binary input as input.binary
- chore: test the dotnet sdk in ci and pack it on release
- feat: add dotnet, rust and typescript sdks
- fix: keep class names that end in a digit
- fix: ignore ansi color codes in log lines and field values
- chore: bump spine
- feat: add json schema for the report
- feat: add --oneline status output
- format
- chore: add benchmark rerun on current digest
- fix: template colon-separated values and mixed hex ids
- feat: add --level filter and grep-ready group rows
- chore: add agent log-investigation benchmark
- fix: cut per-line allocations when reading records
- fix: replace template regexes with byte scanners
- fix: skip redaction scans that cannot match
- fix: bump spine for the shared zizmor config
- chore: bump spine and run tests with the race detector
- chore: run ci through shared spine workflows with a ci-ok gate
- fix: bump go to 1.27.5 and spine
- chore: dedupe helpers and use stdlib benchmarks
- chore: bump node to 26.14.0
- chore: record subcommands with pin v0.0.1-alpha.4
- feat: record and enforce runtime behaviour with pin
- feat: publish to chocolatey
- chore: build the escaped path expectation without filepath.Join
- chore: keep prettier off lockfiles
- chore: format docs
- docs: add digest agent skill
- fix: bound redaction and templating work per record
- fix: end lines at bare cr and keep level of cut json lines
- fix: mask credentials in go header maps and compound keys
- chore: ignore dotnet example build output
- chore: add build script
- feat: summarize logs into readable facts
- chore: ignore .claude and bin
- chore: bump spine to 05b6a00
- chore: bump go to 1.27.4
- Use org-wide CONTRIBUTING and SECURITY

## v0.0.1-alpha.2 - 2026-11-15

second alpha CLI release

- chore: bump spine for the direct npm binary bin
- chore: bump spine and publish homebrew via GitHub App

## v0.0.1-alpha.1 - 2026-11-14

first alpha CLI release
