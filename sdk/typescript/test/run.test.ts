import assert from "node:assert/strict";
import { test } from "node:test";
import { DigestError, run, type Options } from "../src/index.ts";

const testdata = new URL("../../../test/examples/testdata/", import.meta.url)
  .pathname;
const fixture = `${testdata}multi.txt`;
process.env.DIGEST_PATH ??= "/tmp/digest-proto/digest";

const okTestcases: {
  name: string;
  paths: string[];
  options: Options;
  failed: boolean;
  sources: string[];
}[] = [
  { name: "file", paths: [fixture], options: {}, failed: false, sources: [] },
  {
    name: "failOn triggers",
    paths: [fixture],
    options: { failOn: "error" },
    failed: true,
    sources: [],
  },
  {
    name: "stdin input",
    paths: [],
    options: { input: "ERROR boom\nINFO fine\n" },
    failed: false,
    sources: [],
  },
  {
    name: "stdin string with failOn",
    paths: [],
    options: { input: "ERROR boom\n", failOn: "error" },
    failed: true,
    sources: [],
  },
];

for (const tc of okTestcases) {
  test(`run: ${tc.name}`, async () => {
    const { report, failed } = await run(tc.paths, tc.options);
    assert.equal(failed, tc.failed);
    assert.ok(report.input.records > 0);
    assert.equal(
      Object.values(report.levels).reduce((a, b) => a + b, 0),
      report.input.records,
    );
  });
}

const errorTestcases: {
  name: string;
  paths: string[];
  options: Options;
  exitCode: number | null;
  stderr: RegExp;
}[] = [
  {
    name: "missing file",
    paths: ["/nonexistent/x.log"],
    options: {},
    exitCode: 2,
    stderr: /no such file/,
  },
  {
    name: "dash-prefixed path is not a flag",
    paths: ["-x"],
    options: {},
    exitCode: 2,
    stderr: /-x: no such file/,
  },
  {
    name: "missing binary",
    paths: [fixture],
    options: { binary: "/nonexistent/digest" },
    exitCode: null,
    stderr: /^$/,
  },
];

for (const tc of errorTestcases) {
  test(`run error: ${tc.name}`, async () => {
    await assert.rejects(run(tc.paths, tc.options), (err: unknown) => {
      assert.ok(err instanceof DigestError);
      assert.equal(err.exitCode, tc.exitCode);
      assert.match(err.stderr, tc.stderr);
      return true;
    });
  });
}
