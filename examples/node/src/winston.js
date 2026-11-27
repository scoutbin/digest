import winston from "winston";
import { createClock } from "./story.js";

const { combine, timestamp, errors, json } = winston.format;
const clock = createClock();

export const fromWinston = (logger) => ({
  trace: (msg, fields) => logger.silly(msg, fields),
  debug: (msg, fields) => logger.debug(msg, fields),
  info: (msg, fields) => logger.info(msg, fields),
  warn: (msg, fields) => logger.warn(msg, fields),
  error: (msg, { err }) => logger.error(msg, err),
  fatal: (msg) => logger.error(msg),
  request: (fields) => logger.http("request completed", fields),
});

export const log = fromWinston(
  winston.createLogger({
    level: "silly",
    format: combine(
      timestamp({ format: () => clock().toISOString() }),
      errors({ stack: true }),
      json(),
    ),
    defaultMeta: { service: "orders" },
    transports: [new winston.transports.Console()],
  }),
);
