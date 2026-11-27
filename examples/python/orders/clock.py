import logging
from datetime import UTC, datetime

START = datetime(2026, 3, 1, 12, tzinfo=UTC).timestamp()
STEP_SECONDS = 0.25


class FixedClock:
    """Deterministic clock that advances a fixed step on every reading."""

    def __init__(self) -> None:
        self._ticks = 0

    def tick(self) -> float:
        now = START + self._ticks * STEP_SECONDS
        self._ticks += 1
        return now

    def now(self) -> datetime:
        return datetime.fromtimestamp(self.tick(), UTC)


class ClockFilter(logging.Filter):
    def __init__(self, clock: FixedClock) -> None:
        super().__init__()
        self._clock = clock

    def filter(self, record: logging.LogRecord) -> bool:
        record.created = self._clock.tick()
        record.msecs = round(record.created % 1 * 1000)
        record.relativeCreated = (record.created - START) * 1000
        return True


def install(clock: FixedClock) -> None:
    """Stamp every record handled by the currently configured handlers."""
    clock_filter = ClockFilter(clock)
    loggers = [logging.getLogger(), *map(logging.getLogger, logging.root.manager.loggerDict)]
    for logger in loggers:
        for handler in logger.handlers:
            handler.addFilter(clock_filter)
