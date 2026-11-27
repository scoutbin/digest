import logging

from orders import clock
from orders.story import Story, run, stdlib_emit


def main() -> None:
    logging.basicConfig(level=logging.DEBUG, format="%(asctime)s - %(name)s - %(levelname)s - %(message)s")
    clock.install(clock.FixedClock())
    run(Story(stdlib_emit))
