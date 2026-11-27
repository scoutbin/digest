import { createClock } from "./story.js";

const clock = createClock();

const stamp = () => clock().toISOString().replace("T", " ").slice(0, -1);

const pairs = (fields = {}) =>
  Object.entries(fields)
    .map(
      ([key, value]) =>
        ` ${key}=${/\s/.test(value) ? JSON.stringify(value) : value}`,
    )
    .join("");

const trace = (err) => {
  const lines = [];
  for (let e = err; e; e = e.cause)
    lines.push((e === err ? "" : "Caused by: ") + e.stack);
  return lines.join("\n");
};

function createLogger(name) {
  const write = (level) => (msg, fields) =>
    process.stdout.write(
      `[${stamp()}] <${level}> ${name}: ${msg}${pairs(fields)}\n`,
    );
  return {
    trace: write("TRACE"),
    debug: write("DEBUG"),
    info: write("INFO"),
    warn: write("WARN"),
    error: (msg, { err }) => write("ERROR")(`${msg}\n${trace(err)}`),
    fatal: write("FATAL"),
  };
}

const http = createLogger("http");

export const log = {
  ...createLogger("orders"),
  request: ({ method, url, status }) =>
    http.info(`${method} ${url} -> ${status}`),
};
