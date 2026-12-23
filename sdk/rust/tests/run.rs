use scoutbin_digest::{Error, Level, Options, run};
use std::path::PathBuf;

fn fixture() -> String {
    format!(
        "{}/../../test/examples/testdata/native/go-log.log",
        env!("CARGO_MANIFEST_DIR")
    )
}

// Tests find the binary through DIGEST_PATH, as the library does by default.
fn require_binary() {
    assert!(
        std::env::var_os("DIGEST_PATH").is_some(),
        "set DIGEST_PATH to the digest binary"
    );
}

#[test]
fn reports_by_path_and_by_input_alike() {
    require_binary();
    let log = std::fs::read(fixture()).unwrap();
    let by_path = run([fixture()], &Options::default()).unwrap();
    let by_input = run(
        std::iter::empty::<&str>(),
        &Options {
            input: Some(log),
            ..Options::default()
        },
    )
    .unwrap();

    assert!(!by_path.failed);
    assert_eq!(by_path.report.input.records, 31);
    assert_eq!(by_path.report.levels.error, 1);
    assert_eq!(by_input.report.input.records, 31);
    assert!(by_input.report.time.is_some());
    let counts = |r: &scoutbin_digest::Report| {
        r.groups
            .iter()
            .map(|g| (g.template.clone(), g.count))
            .collect::<Vec<_>>()
    };
    assert_eq!(counts(&by_input.report), counts(&by_path.report));
}

#[test]
fn fail_on_threshold_sets_failed_and_keeps_report() {
    require_binary();
    let testcases = [(Level::Error, true), (Level::Fatal, false)];
    for (fail_on, failed) in testcases {
        let result = run(
            [fixture()],
            &Options {
                fail_on: Some(fail_on),
                ..Options::default()
            },
        )
        .unwrap();
        assert_eq!(result.failed, failed, "fail_on {fail_on}");
        assert_eq!(result.report.input.records, 31);
    }
}

#[test]
fn level_filters_groups() {
    require_binary();
    let result = run(
        [fixture()],
        &Options {
            level: Some(Level::Error),
            ..Options::default()
        },
    )
    .unwrap();
    assert!(!result.report.groups.is_empty());
    assert!(result.report.groups.iter().all(|g| g.level == Level::Error));
}

#[test]
fn dash_prefixed_path_is_a_file_not_a_flag() {
    require_binary();
    let Err(Error::Exit { code, stderr }) = run(["--fail-on=error"], &Options::default()) else {
        panic!("expected exit error");
    };
    assert_eq!(code, Some(2));
    assert!(stderr.contains("no such file"), "stderr: {stderr}");
}

#[test]
fn missing_file_is_exit_2_with_stderr() {
    require_binary();
    let Err(Error::Exit { code, stderr }) = run(["/nonexistent/app.log"], &Options::default())
    else {
        panic!("expected exit error");
    };
    assert_eq!(code, Some(2));
    assert!(stderr.contains("/nonexistent/app.log"), "stderr: {stderr}");
}

#[test]
fn missing_binary_is_io_error() {
    let options = Options {
        binary: Some(PathBuf::from("/nonexistent/digest")),
        ..Options::default()
    };
    assert!(matches!(
        run([fixture()], &options),
        Err(Error::Io(e)) if e.kind() == std::io::ErrorKind::NotFound
    ));
}
