import { readFileSync } from "node:fs";
import { run } from "./story.js";

const stacks = readFileSync(
  new URL("../stacks", import.meta.url),
  "utf8",
).split("\n");
const stack = process.argv[2];
if (!stack || !stacks.includes(stack)) {
  process.stderr.write(
    `usage: main.js <stack>\nstacks: ${stacks.join(" ").trim()}\n`,
  );
  process.exit(2);
}

const crash = stack.endsWith("-crash");
const { log, middleware } = await import(
  `./${crash ? stack.slice(0, -"-crash".length) : stack}.js`
);
await run(log, { middleware, crash });
