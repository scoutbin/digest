import logging
from typing import Any

import structlog
from structlog.typing import EventDict, Processor, WrappedLogger

from orders.clock import FixedClock
from orders.story import Story


class FixedTimeStamper:
    """structlog.processors.TimeStamper(utc=True) backed by a fixed clock."""

    def __init__(self, clock: FixedClock, fmt: str = "iso") -> None:
        self._clock = clock
        self._fmt = fmt

    def __call__(self, logger: WrappedLogger, method: str, event_dict: EventDict) -> EventDict:
        now = self._clock.now()
        event_dict["timestamp"] = (
            now.isoformat().replace("+00:00", "Z") if self._fmt == "iso" else now.strftime(self._fmt)
        )
        return event_dict


def emit(level: int, _logger: str, msg: str, /, *, exc_info: bool = False, **fields: Any) -> None:
    if exc_info:
        fields["exc_info"] = True
    structlog.get_logger().log(level, msg, **fields)


def story(processors: list[Processor]) -> Story:
    structlog.configure(
        processors=processors,
        wrapper_class=structlog.make_filtering_bound_logger(logging.DEBUG),
    )
    return Story(emit)
