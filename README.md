# digest

digest turns logs into readable facts. It is built on [spine](https://github.com/scoutbin/spine), which provides the command framework.

## Install

Homebrew:

```sh
brew install scoutbin/tap/digest
```

npm:

```sh
npm install -g @scoutbin/digest
```

macOS and Linux (needs curl or wget):

```sh
curl -fsSL https://raw.githubusercontent.com/scoutbin/digest/main/install.sh | sh
```

Windows (PowerShell 5.1 or pwsh):

```powershell
irm https://raw.githubusercontent.com/scoutbin/digest/main/install.ps1 | iex
```

You can also download an archive from GitHub Releases. Archives are named `digest_<version>_<os>_<arch>.tar.gz` (`.zip` on Windows) and come with `checksums.txt`. Both installers verify the SHA-256 checksum before they install anything.

Run `digest version` to confirm the install. The command is also available as `dg`.

### Installer options

Set these as environment variables before running an installer.

| Variable                   | Default                                                                | Purpose                                                                                                      |
| -------------------------- | ---------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------ |
| `DIGEST_VERSION`           | newest release on the track                                            | Install this tag, such as `v0.1.1`. Takes precedence over `DIGEST_TRACK`                                     |
| `DIGEST_TRACK`             | `stable`                                                               | `stable`, `alpha`, `beta` or `rc`                                                                            |
| `DIGEST_INSTALL_DIR`       | `~/.local/bin` (install.sh), `%LOCALAPPDATA%\digest\bin` (install.ps1) | Install directory                                                                                            |
| `DIGEST_NO_MODIFY_PATH`    | unset                                                                  | Set to `1` to leave your PATH alone                                                                          |
| `DIGEST_GITHUB_TOKEN`      | none                                                                   | Token for the release lookup. Not used for downloads                                                         |
| `DIGEST_DOWNLOAD_BASE_URL` | GitHub                                                                 | install.sh only. Mirror for release assets, starting with `https://` or `file://`. Requires `DIGEST_VERSION` |

Example:

```sh
curl -fsSL https://raw.githubusercontent.com/scoutbin/digest/main/install.sh | DIGEST_VERSION=v0.1.1 sh
```

## Usage

```sh
digest [flags] [path...]
```

digest reads log files in the order given, in JSON, logfmt or plain text, and prints a summary: how many records there are at each level, when they happened and which warnings, errors and fatals repeat, with a redacted sample and its `path:line`. The output size depends on the number of distinct problems, not on the length of the log.

```sh
digest app.log
digest a.log b.log
kubectl logs web-0 | digest
digest - extra.log
digest --json app.log
digest --fail-on error app.log
digest --level error app.log
digest --oneline app.log
digest app.log | grep timeout
```

- With no path, digest reads stdin. `-` reads stdin too and may appear once. Use `--` before a path that starts with `-` or is named like a command, for example `digest -- version`.
- Flags may come before or after paths.
- `--fail-on <level>` exits 1 when a record is at or above `fatal`, `error`, `warn`, `info`, `debug` or `trace`. The summary is still printed to stdout, followed by a `fail:` line on stderr.
- `--level <level>` shows only groups at or above that level, in the summary and in `--json`. Use `--level error` to cut warn groups. The counts stay whole, and `--fail-on` still looks at every record.
- Each group starts with a row that holds its level, count, first `path:line` and template, so a `grep` hit stands alone.
- `--json` prints the same facts as JSON. `input.binary` is `true` when the input is compressed or holds NUL bytes, so it is not a readable log.
- `--oneline` prints one status line: the highest problem level or `ok`, the count per problem level, and the most frequent group of the highest level, for example `error  12 errors, 4 warns in 5 groups, 1500 records; top error x9 app.log:42  db timeout after <num>ms`. It follows `--level`. With `--json` it prints the same status as a compact JSON object with `status`, the counts and the `top` group.
- On a terminal, progress is shown on stderr. Pipes and `--json` stay quiet.

Exit codes: 0 for a summary, 1 when `--fail-on` triggers, 2 for a usage error, a missing or unreadable path, or a read error. stdout is empty on exit 2.

### Redaction

Samples and templates are redacted: IP addresses, emails, phone numbers, IBANs, cards, tokens and values under credential or personal-data keys are masked. A secret written as a plain short word in free text, such as `logged in with hunter2`, is not recognised. In free text, an unquoted value under a sensitive key ends at the first whitespace, so `password: correct horse battery` masks only `correct`. It also ends before a `,`, `;` or `&` that starts another `key=value` or `key:value` pair, when the value before it has no `=` or `:`. In a URL query value, `&` and `#` also end it. Closing `)`, `]` or `}` at the end of the value can be cut off too, while the net count of their bracket kind over the whole value (closers minus openers) is above zero and a bracket of that kind is still open before the key. Each cut uses up one such open bracket. A `,` or `;` right after the cut closers is left out of the mask with them. Under an `authorization` key, a credential of ASCII letters only and at most 20 characters, as in `Authorization: hunter retry`, is read as a scheme and stays visible. A key written as one lowercase word is recognised only for a fixed set of compounds, such as `accesstoken`, `sessionid` and `passwordhash`, or a word ending in `token` or `secret`. A bracketed key such as `user[password]=hunter2`, as in Rails and PHP form parameters, is not recognised as a sensitive key. Class names that contain a credential word, such as `c.e.s.web.AuthController`, are still masked. A sensitive word anywhere in a dotted key, logger names included, masks the value, so `com.example.shop.auth.LoginListener : Login rejected` masks the first message word. Named binds without a sigil, such as `param_1=hunter2`, are not recognised. digest reduces exposure but is not a data-loss-prevention tool.

Only the first 4096 bytes of a message or field value are redacted and read, cut back to a whole word, and the end of that text is dropped, so a secret across the cut is never shown in part. Messages that differ only after that point share a group, and a single word longer than 4096 bytes leaves its message or value empty.

## Commands

- `digest version` prints the version, commit, build time, OS and architecture. The first line looks like `digest v0.1.1`. Add `--json` for machine-readable output.
- `digest info` prints the executable path, the install channel (`install.sh`, `npm`, `homebrew` or `unknown`) and the version.
- `digest check` compares the build with the newest release on its track. It exits with 1 when an update exists.
- `digest upgrade` is available on macOS and Linux. For installs made with install.sh, it replaces the binary after the checksum passes. Use `--version <tag>` to pin a tag, which is also limited to install.sh installs. For npm and Homebrew installs, it prints the command to run instead. On Windows, run install.ps1 again to update.

Global flags: `--version`, `--json`, `--no-color` (also set by the `NO_COLOR` environment variable), and `-h` or `--help`.

Exit codes for commands: 0 for success, 1 when `check` finds an update, 2 for any other error.

## GitHub Action

The action installs the digest binary. It does not run digest.

```yaml
- uses: scoutbin/digest@v0.0.1
  with:
    version: v0.0.1
- run: digest version
```

The ref after `@` selects the action code, not the installed version. If you leave out `version`, the action installs the newest release on `track`, whatever the ref is. You can use a full commit SHA as the ref instead of the tag.

| Input         | Default                     | Purpose                                         |
| ------------- | --------------------------- | ----------------------------------------------- |
| `version`     | newest release on the track | Install this tag. Takes precedence over `track` |
| `track`       | `stable`                    | `stable`, `alpha`, `beta` or `rc`               |
| `install-dir` | `$RUNNER_TEMP/digest/bin`   | Install directory                               |
| `token`       | `github.token`              | Token for the release lookup                    |

Outputs: `version` (the installed tag) and `path` (the path to the executable).

## SDKs

`sdk/` holds typed wrappers for .NET, Rust and TypeScript. Each runs the `digest` binary (from an explicit path, `DIGEST_PATH` or `PATH`) and returns the `--json` report.

The .NET package `Scoutbin.Digest` is a `.nupkg` asset on the GitHub release, not on a registry. Download it into a folder and add that folder as a NuGet source. Use the same version as the CLI. The Rust and TypeScript SDKs are not packaged yet; build them from source.

## Examples

`examples/<lang>/` holds real programs for node, python, dotnet, java and go. Each logs through the stacks people use, and each runs in a Docker image that takes a stack name. The captured logs and digest's expected output are committed in `test/examples/testdata/native/`. [SPEC.md](SPEC.md) section 13 lists the stacks.

Recapture the logs (needs Docker):

```sh
scripts/capture-examples.sh [-o DIR] [lang...]
```

Regenerate the expected output from the committed logs:

```sh
go test ./test/examples -run TestNativeGoldens -update
```

`scripts/check-examples.sh` recaptures into a temp dir and checks that counts, formats, levels and groups still match the goldens. Normal CI needs only Go.

## Behaviour

[pin.lock](pin.lock) records what a typical digest run does on Linux, and CI enforces it with [pin](https://github.com/scoutbin/pin) on every change. digest makes no network connections, writes no files and starts no programs. The run is [scripts/pin-run.sh](scripts/pin-run.sh).

## Feedback

Report bugs and request features in [GitHub Issues](https://github.com/scoutbin/digest/issues). See [CONTRIBUTING.md](https://github.com/scoutbin/.github/blob/main/CONTRIBUTING.md) for what a good report includes. digest does not accept pull requests. Report security vulnerabilities as described in [SECURITY.md](https://github.com/scoutbin/.github/blob/main/SECURITY.md).

## License

Apache-2.0. See [LICENSE](LICENSE).
