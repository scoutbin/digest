import pino from "pino";
import pinoHttp from "pino-http";
import { createClock } from "./story.js";

const clock = createClock();
const logger = pino({
  level: "trace",
  base: undefined,
  timestamp: () => `,"time":${clock().getTime()}`,
});

const at = (level) => (msg, fields) =>
  fields ? logger[level](fields, msg) : logger[level](msg);

export const log = Object.fromEntries(
  ["trace", "debug", "info", "warn", "error", "fatal"].map((level) => [
    level,
    at(level),
  ]),
);

export const middleware = pinoHttp({
  logger,
  serializers: {
    req: ({ id, method, url }) => ({ id, method, url }),
    res: ({ statusCode }) => ({ statusCode }),
  },
  customSuccessObject: (req, res, { responseTime, ...fields }) => fields,
  customErrorObject: (req, res, err, { responseTime, ...fields }) => fields,
});
