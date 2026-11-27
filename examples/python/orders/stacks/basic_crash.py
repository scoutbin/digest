import logging

from orders import clock
from orders.story import Story, serve, stdlib_emit


def main() -> None:
    logging.basicConfig(level=logging.DEBUG)
    clock.install(clock.FixedClock())
    story = Story(stdlib_emit)
    serve(story)
    story.outage()
    story.charge()
