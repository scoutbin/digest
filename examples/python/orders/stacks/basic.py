import logging

from orders import clock
from orders.story import Story, run, stdlib_emit


def main() -> None:
    logging.basicConfig(level=logging.DEBUG)
    clock.install(clock.FixedClock())
    run(Story(stdlib_emit))
