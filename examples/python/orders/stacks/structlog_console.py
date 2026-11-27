import structlog

from orders.clock import FixedClock
from orders.story import run
from orders.structured import FixedTimeStamper, story


def main() -> None:
    run(
        story(
            [
                structlog.contextvars.merge_contextvars,
                structlog.processors.add_log_level,
                structlog.processors.StackInfoRenderer(),
                structlog.dev.set_exc_info,
                FixedTimeStamper(FixedClock(), "%Y-%m-%d %H:%M:%S"),
                structlog.dev.ConsoleRenderer(colors=False),
            ]
        )
    )
