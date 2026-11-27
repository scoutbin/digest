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
                FixedTimeStamper(FixedClock()),
                structlog.processors.dict_tracebacks,
                structlog.processors.JSONRenderer(),
            ]
        )
    )
