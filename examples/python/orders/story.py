import logging
from dataclasses import dataclass, field
from typing import Protocol

CARD = "4111 1111 1111 1111"
ORDERS: dict[str, dict[str, str]] = {"1001": {"status": "shipped"}, "42": {}}


class Emit(Protocol):
    def __call__(
        self, level: int, logger: str, msg: str, /, *, exc_info: bool = False, **fields: object
    ) -> None: ...


class PaymentError(Exception):
    pass


def stdlib_emit(
    level: int, logger: str, msg: str, /, *, exc_info: bool = False, **fields: object
) -> None:
    logging.getLogger(logger).log(level, msg, exc_info=exc_info, extra=fields)


@dataclass
class Story:
    emit: Emit = field(repr=False)

    def startup(self) -> None:
        self.emit(logging.INFO, "orders", "starting orders service v1.4.2", version="1.4.2")
        self.emit(
            logging.DEBUG,
            "orders.config",
            "config loaded from /etc/orders/config.yaml: env=production pool_size=10 payments_timeout=5s",
        )

    def listening(self) -> None:
        self.emit(logging.INFO, "orders", "listening on port 8080", port=8080)

    def request(self, method: str, path: str, status: int) -> None:
        level = logging.ERROR if status >= 500 else logging.WARNING if status >= 400 else logging.INFO
        self.emit(level, "orders.http", f"{method} {path} {status}", method=method, path=path, status=status)

    def sign_in(self) -> None:
        self.emit(logging.INFO, "orders.auth", "user signed in: alice@example.com", user="alice@example.com")

    def connect_db(self) -> None:
        self.emit(logging.DEBUG, "orders.db", "connecting to postgres://app:s3cr3t-pw@db.internal:5432/orders")
        self.emit(logging.INFO, "orders.db", "database connection established")

    def find_order(self, order_id: str) -> str | None:
        order = ORDERS.get(order_id)
        return None if order is None else order["status"]

    def order_failed(self) -> None:
        self.emit(logging.ERROR, "orders.http", "unhandled error while serving GET /api/orders/42", exc_info=True)

    def charge(self) -> None:
        self.emit(logging.DEBUG, "orders.payments", "calling payments api with token=sk_live_51HqT9xExampleKey")
        self.emit(
            logging.DEBUG,
            "orders.payments",
            "request headers: Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJhbGljZSJ9.c2lnbmF0dXJl",
        )
        for attempt in range(1, 4):
            self.emit(
                logging.WARNING,
                "orders.payments",
                f"payment provider timeout, retrying (attempt {attempt} of 3)",
                attempt=attempt,
            )
        try:
            self._connect_provider()
        except ConnectionRefusedError as exc:
            raise PaymentError(f"payment failed for card {CARD}") from exc

    def checkout(self) -> None:
        try:
            self.charge()
        except PaymentError:
            self.emit(logging.ERROR, "orders.payments", f"payment failed for card {CARD}", exc_info=True)

    def outage(self) -> None:
        self.emit(logging.CRITICAL, "orders.payments", "payment provider unreachable, checkout disabled")

    def shutdown(self) -> None:
        self.emit(logging.INFO, "orders", "received SIGTERM, shutting down gracefully")
        self.emit(logging.INFO, "orders", "shutdown complete")

    def _connect_provider(self) -> None:
        raise ConnectionRefusedError(111, "Connection refused")


def serve(story: Story) -> None:
    story.startup()
    story.listening()
    story.request("GET", "/health", 200)
    story.sign_in()
    story.request("POST", "/api/login", 200)
    story.connect_db()
    story.request("GET", "/api/orders", 200)
    story.request("POST", "/api/orders", 201)
    story.request("GET", "/api/orders/999", 404)
    try:
        story.find_order("42")
    except KeyError:
        story.order_failed()
    story.request("GET", "/api/orders/42", 500)


def run(story: Story) -> None:
    serve(story)
    story.checkout()
    story.request("POST", "/api/checkout", 500)
    story.outage()
    story.shutdown()
