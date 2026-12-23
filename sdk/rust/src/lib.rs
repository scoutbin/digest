//! Runs the `digest` CLI and returns its report as typed values.
//!
//! ```no_run
//! use scoutbin_digest::{run, Options};
//!
//! let result = run(["app.log"], &Options::default())?;
//! println!("{} records", result.report.input.records);
//! # Ok::<(), scoutbin_digest::Error>(())
//! ```

mod types;

use std::ffi::{OsStr, OsString};
use std::fmt;
use std::io::Write;
use std::path::PathBuf;
use std::process::{Command, Stdio};
use std::thread;

pub use types::{Formats, Group, Input, Level, Levels, Location, Report, Source, Time, Timestamp};

/// Outcome of a successful run. `failed` is true when `fail_on` triggered (exit 1);
/// the report is valid either way.
#[derive(Debug)]
pub struct Result {
    pub report: Report,
    pub failed: bool,
}

#[derive(Debug, Default, Clone)]
pub struct Options {
    /// Show only groups at or above this level.
    pub level: Option<Level>,
    /// Report failure when any record is at or above this level.
    pub fail_on: Option<Level>,
    /// Bytes fed to stdin and read as `-`, after any paths.
    pub input: Option<Vec<u8>>,
    /// Binary to run. Falls back to `DIGEST_PATH`, then `digest` on `PATH`.
    pub binary: Option<PathBuf>,
}

#[derive(Debug)]
pub enum Error {
    /// The binary could not be started or its pipes failed.
    Io(std::io::Error),
    /// The binary exited with a code other than 0 or 1. `code` is `None` when killed by a signal.
    Exit { code: Option<i32>, stderr: String },
    /// Stdout was not a valid report.
    Parse {
        source: serde_json::Error,
        stderr: String,
    },
}

impl fmt::Display for Error {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Error::Io(e) => write!(f, "run digest: {e}"),
            Error::Exit {
                code: Some(c),
                stderr,
            } => write!(f, "digest exited with {c}: {}", stderr.trim()),
            Error::Exit { code: None, stderr } => {
                write!(f, "digest was terminated: {}", stderr.trim())
            }
            Error::Parse { source, .. } => write!(f, "invalid digest output: {source}"),
        }
    }
}

impl std::error::Error for Error {
    fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
        match self {
            Error::Io(e) => Some(e),
            Error::Parse { source, .. } => Some(source),
            Error::Exit { .. } => None,
        }
    }
}

impl From<std::io::Error> for Error {
    fn from(e: std::io::Error) -> Self {
        Error::Io(e)
    }
}

/// Runs digest over `paths` (and `options.input`, when given) and parses the report.
pub fn run<I, P>(paths: I, options: &Options) -> std::result::Result<Result, Error>
where
    I: IntoIterator<Item = P>,
    P: AsRef<OsStr>,
{
    let mut cmd = Command::new(binary(options));
    cmd.arg("--json");
    if let Some(level) = &options.level {
        cmd.arg("--level").arg(level.to_string());
    }
    if let Some(level) = &options.fail_on {
        cmd.arg("--fail-on").arg(level.to_string());
    }
    // `--` keeps a path that starts with `-` from being read as a flag.
    cmd.arg("--").args(paths);
    if options.input.is_some() {
        cmd.arg("-");
    }
    cmd.stdin(if options.input.is_some() {
        Stdio::piped()
    } else {
        Stdio::null()
    })
    .stdout(Stdio::piped())
    .stderr(Stdio::piped());

    let mut child = cmd.spawn()?;
    // Write on a thread so a large input cannot deadlock against the output pipes.
    let writer = options
        .input
        .clone()
        .zip(child.stdin.take())
        .map(|(input, mut stdin)| {
            thread::spawn(move || {
                // A broken pipe means digest exited early; its exit status explains why.
                let _ = stdin.write_all(&input);
            })
        });
    let output = child.wait_with_output()?;
    if let Some(writer) = writer {
        let _ = writer.join();
    }

    let stderr = String::from_utf8_lossy(&output.stderr).into_owned();
    let failed = match output.status.code() {
        Some(0) => false,
        Some(1) => true,
        code => return Err(Error::Exit { code, stderr }),
    };
    match serde_json::from_slice(&output.stdout) {
        Ok(report) => Ok(Result { report, failed }),
        Err(source) => Err(Error::Parse { source, stderr }),
    }
}

fn binary(options: &Options) -> OsString {
    options
        .binary
        .as_ref()
        .map(|p| p.as_os_str().to_owned())
        .or_else(|| std::env::var_os("DIGEST_PATH").filter(|v| !v.is_empty()))
        .unwrap_or_else(|| "digest".into())
}
