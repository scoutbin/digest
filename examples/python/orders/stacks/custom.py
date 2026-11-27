import logging
from datetime import UTC, datetime

from orders import clock
from orders.story import Story, run, stdlib_emit

RESERVED = {*vars(logging.makeLogRecord({})), "message", "asctime"}


class PipeFormatter(logging.Formatter):
    """Formats records as `time | LEVEL | logger | message | key=value ...`."""

    def format(self, record: logging.LogRecord) -> str:
        stamp = datetime.fromtimestamp(record.created, UTC).strftime("%Y-%m-%dT%H:%M:%S")
        parts = [f"{stamp}.{int(record.msecs):03d}Z", f"{record.levelname:<8}", record.name, record.getMessage()]
        fields = " ".join(f"{key}={value}" for key, value in vars(record).items() if key not in RESERVED)
        if fields:
            parts.append(fields)
        line = " | ".join(parts)
        if record.exc_info:
            line += "\n" + self.formatException(record.exc_info)
        return line


def main() -> None:
    handler = logging.StreamHandler()
    handler.setFormatter(PipeFormatter())
    root = logging.getLogger()
    root.addHandler(handler)
    root.setLevel(logging.DEBUG)
    clock.install(clock.FixedClock())
    run(Story(stdlib_emit))
