import importlib
import re
import sys

STACK = re.compile(r"[a-z0-9][a-z0-9-]*")


def main() -> None:
    if len(sys.argv) != 2 or not STACK.fullmatch(sys.argv[1]):
        sys.exit("usage: python -m orders <stack>")
    module = sys.argv[1].replace("-", "_")
    try:
        stack = importlib.import_module(f"orders.stacks.{module}")
    except ModuleNotFoundError:
        sys.exit(f"unknown stack: {sys.argv[1]}")
    stack.main()


if __name__ == "__main__":
    main()
