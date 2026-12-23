import { spawn } from "node:child_process";
import type { Digest1, Level } from "./report.generated.ts";

export type {
  Group,
  Input,
  Level,
  Levels,
  Location,
  Source,
  Time,
  Timestamp,
} from "./report.generated.ts";
export type Report = Digest1;

export interface Options {
  /** Show only groups at or above this level. */
  level?: Exclude<Level, "none">;
  /** Report failed=true when any record is at or above this level. */
  failOn?: Exclude<Level, "none">;
  /** Fed to stdin, read as the source `-`. */
  input?: string | Uint8Array;
  /** Path to the digest binary. Defaults to $DIGEST_PATH, then `digest` on PATH. */
  binary?: string;
}

export interface Result {
  report: Report;
  /** True when digest exited 1 because --fail-on matched. */
  failed: boolean;
}

export class DigestError extends Error {
  readonly exitCode: number | null;
  readonly stderr: string;

  constructor(
    message: string,
    exitCode: number | null,
    stderr: string,
    options?: ErrorOptions,
  ) {
    super(message, options);
    this.name = "DigestError";
    this.exitCode = exitCode;
    this.stderr = stderr;
  }
}

export async function run(
  paths: readonly string[] = [],
  options: Options = {},
): Promise<Result> {
  const binary = options.binary ?? process.env.DIGEST_PATH ?? "digest";
  const args = ["--json"];
  if (options.level) args.push("--level", options.level);
  if (options.failOn) args.push("--fail-on", options.failOn);
  const operands = options.input === undefined ? [...paths] : [...paths, "-"];
  args.push("--", ...operands);

  const { code, stdout, stderr } = await exec(binary, args, options.input);
  if (code !== 0 && code !== 1) {
    throw new DigestError(
      `digest exited with code ${code}: ${stderr.trim()}`,
      code,
      stderr,
    );
  }
  try {
    return { report: JSON.parse(stdout) as Report, failed: code === 1 };
  } catch (cause) {
    throw new DigestError("digest produced invalid JSON", code, stderr, {
      cause,
    });
  }
}

function exec(binary: string, args: string[], input?: string | Uint8Array) {
  return new Promise<{ code: number | null; stdout: string; stderr: string }>(
    (resolve, reject) => {
      const child = spawn(binary, args, {
        stdio: ["pipe", "pipe", "pipe"],
        shell: false,
      });
      const out: Buffer[] = [];
      const err: Buffer[] = [];
      child.stdout.on("data", (chunk: Buffer) => out.push(chunk));
      child.stderr.on("data", (chunk: Buffer) => err.push(chunk));
      child.stdin.on("error", () => {}); // EPIPE when the process exits before reading all input
      child.on("error", (cause) =>
        reject(
          new DigestError(`cannot run ${binary}: ${cause.message}`, null, "", {
            cause,
          }),
        ),
      );
      child.on("close", (code) =>
        resolve({
          code,
          stdout: Buffer.concat(out).toString("utf8"),
          stderr: Buffer.concat(err).toString("utf8"),
        }),
      );
      child.stdin.end(input);
    },
  );
}
