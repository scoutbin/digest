import { createServer } from "node:http";

export const service = { name: "orders", version: "1.4.2", port: 8080 };

const databaseUrl = "postgres://app:s3cr3t-pw@db.internal:5432/orders";
const paymentsUrl =
  "https://payments.example.com/v1/charges?token=sk_live_51HqT9xExampleKey";
const paymentsAuth =
  "Bearer eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJvcmRlcnMifQ.c2lnbmF0dXJl";

const requests = [
  ["GET", "/health"],
  ["POST", "/login"],
  ["GET", "/orders/1001"],
  ["POST", "/orders"],
  ["GET", "/orders/9999"],
  ["POST", "/orders/1002/pay"],
  ["GET", "/orders?status=open"],
];

export function createClock(start = "2026-03-01T12:00:00.000Z", stepMs = 250) {
  let next = Date.parse(start);
  return () => {
    const now = new Date(next);
    next += stepMs;
    return now;
  };
}

function chargeCard(log) {
  log.info("calling payments", { url: paymentsUrl });
  log.trace("payments request headers", { authorization: paymentsAuth });
  for (let attempt = 1; attempt <= 3; attempt++) {
    log.warn(`payment provider timeout, retrying (attempt ${attempt} of 3)`);
  }
  const cause = Object.assign(new Error("connect ECONNREFUSED 10.20.0.7:443"), {
    code: "ECONNREFUSED",
  });
  return new Error("payment provider request failed", { cause });
}

const orders = new Map([["1002", { id: 1002, total: 4999 }]]);

function route(log, req, res) {
  const send = (status) => {
    res.statusCode = status;
    res.end();
  };

  switch (`${req.method} ${req.url}`) {
    case "GET /health":
    case "GET /orders/1001":
    case "GET /orders?status=open":
      return send(200);
    case "POST /login":
      log.info("user signed in", { email: "alice@example.com" });
      return send(200);
    case "POST /orders":
      log.info("order created", { orderId: 1002 });
      return send(201);
    case "POST /orders/1002/pay":
      log.error("payment failed for card 4111 1111 1111 1111", {
        err: chargeCard(log),
      });
      return send(500);
    case "POST /orders/1002/refund": {
      const refund = orders.get("1002").refund;
      log.info("refund issued", { amount: refund.amount });
      return send(200);
    }
    default:
      return send(404);
  }
}

async function serve(log, middleware) {
  let finished;
  const server = createServer((req, res) => {
    finished = new Promise((resolve) => res.on("finish", resolve));
    middleware?.(req, res);
    res.on("finish", () =>
      log.request?.({
        method: req.method,
        url: req.url,
        status: res.statusCode,
      }),
    );
    route(log, req, res);
  });
  await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
  const { port } = server.address();

  const call = async (method, path) => {
    const res = await fetch(`http://127.0.0.1:${port}${path}`, { method });
    await res.arrayBuffer();
    await finished;
  };
  const close = () => {
    server.closeAllConnections();
    return new Promise((resolve) => server.close(resolve));
  };
  return { call, close };
}

export async function run(log, { middleware, crash = false } = {}) {
  log.info(`starting ${service.name} v${service.version}`);
  log.debug("config loaded", {
    env: "production",
    port: service.port,
    dbPool: 10,
  });
  log.info("connecting to database", { url: databaseUrl });
  log.info("database connected");
  const server = await serve(log, middleware);
  log.info(`listening on port ${service.port}`);

  for (const [method, path] of requests) {
    await server.call(method, path);
  }
  if (crash) {
    await server.call("POST", "/orders/1002/refund");
  }

  log.fatal("payment provider unavailable, refusing new orders");
  log.info("received SIGTERM, shutting down");
  await server.close();
  log.info("http server closed");
  log.info("database pool closed");
  log.info("shutdown complete");
}
