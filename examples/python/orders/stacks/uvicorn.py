import asyncio
import copy
import http.client
import logging
from typing import Any

import uvicorn
from uvicorn.config import LOGGING_CONFIG

from orders import clock
from orders.story import Story, stdlib_emit

HOST = "127.0.0.1"
PORT = 8080
CLIENT_PORT = 50000
REQUESTS = [
    ("GET", "/health"),
    ("POST", "/api/login"),
    ("GET", "/api/orders"),
    ("POST", "/api/orders"),
    ("GET", "/api/orders/999"),
    ("GET", "/api/orders/42"),
    ("POST", "/api/checkout"),
]


class OrdersApp:
    def __init__(self, story: Story) -> None:
        self.story = story

    async def __call__(self, scope: dict[str, Any], receive: Any, send: Any) -> None:
        if scope["type"] == "lifespan":
            await self.lifespan(receive, send)
        else:
            status = self.handle(scope["method"], scope["path"])
            await send({"type": "http.response.start", "status": status, "headers": []})
            await send({"type": "http.response.body", "body": b""})

    async def lifespan(self, receive: Any, send: Any) -> None:
        while True:
            message = await receive()
            if message["type"] == "lifespan.startup":
                self.story.startup()
                await send({"type": "lifespan.startup.complete"})
            elif message["type"] == "lifespan.shutdown":
                self.story.shutdown()
                await send({"type": "lifespan.shutdown.complete"})
                return

    def handle(self, method: str, path: str) -> int:
        match method, path:
            case "POST", "/api/login":
                self.story.sign_in()
            case "GET", "/api/orders":
                self.story.connect_db()
            case "POST", "/api/orders":
                return 201
            case "GET", "/health":
                pass
            case "GET", _ if path.startswith("/api/orders/"):
                return 200 if self.story.find_order(path.removeprefix("/api/orders/")) else 404
            case "POST", "/api/checkout":
                self.story.checkout()
                self.story.outage()
                return 500
            case _:
                return 404
        return 200


def fetch(method: str, path: str, source_port: int) -> None:
    conn = http.client.HTTPConnection(HOST, PORT, source_address=(HOST, source_port))
    try:
        conn.request(method, path)
        conn.getresponse().read()
    finally:
        conn.close()


async def drive(server: uvicorn.Server) -> None:
    serving = asyncio.create_task(server.serve())
    while not server.started:
        await asyncio.sleep(0.01)
    for offset, (method, path) in enumerate(REQUESTS, start=1):
        await asyncio.to_thread(fetch, method, path, CLIENT_PORT + offset)
    server.should_exit = True
    await serving


def main() -> None:
    logging.basicConfig(level=logging.DEBUG)
    log_config = copy.deepcopy(LOGGING_CONFIG)
    log_config["handlers"]["access"]["stream"] = "ext://sys.stderr"
    config = uvicorn.Config(OrdersApp(Story(stdlib_emit)), host=HOST, port=PORT, log_config=log_config)
    clock.install(clock.FixedClock())
    asyncio.run(drive(uvicorn.Server(config)))
