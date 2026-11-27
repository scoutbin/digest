import winston from "winston";
import { fromWinston } from "./winston.js";

export const log = fromWinston(
  winston.createLogger({
    level: "silly",
    format: winston.format.simple(),
    transports: [new winston.transports.Console()],
  }),
);
