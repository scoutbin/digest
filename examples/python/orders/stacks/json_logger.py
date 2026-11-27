import logging

from pythonjsonlogger.json import JsonFormatter

from orders import clock
from orders.story import Story, run, stdlib_emit


def main() -> None:
    handler = logging.StreamHandler()
    handler.setFormatter(JsonFormatter("%(asctime)s %(levelname)s %(name)s %(message)s"))
    root = logging.getLogger()
    root.addHandler(handler)
    root.setLevel(logging.DEBUG)
    clock.install(clock.FixedClock())
    run(Story(stdlib_emit))
