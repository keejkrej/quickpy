#!/usr/bin/env python3
"""Module docstring."""

import os
import sys as system
from typing import (
    Any,
    Optional,
)


CONSTANT = 42
FLOATS = [3.14, .5, 5., 1e10, 1_000_000, 0x_ff, 0o777, 0b1010, 1j]


class Greeter:
    """A greeter."""

    def __init__(self, name: str = "world") -> None:
        self.name = name
        self._count = 0

    def greet(self, *, loud: bool = False) -> str:
        message = f"Hello, {self.name}!"
        if loud:
            message = message.upper()
        return message


def main() -> int:
    greeter = Greeter()
    total = 0
    for i in range(10):
        if i % 2 == 0:
            total += i
        elif i == 7:
            continue
        else:
            total -= 1
    while total > 100:
        total //= 2
    try:
        result = 10 / total
    except ZeroDivisionError as exc:
        print(f"oops: {exc}")
        raise
    finally:
        del total
    values = {k: v for k, v in enumerate("abc")}
    squares = [x ** 2 for x in range(5) if x != 3]
    assert squares, "non-empty"
    global CONSTANT
    return 0 if values else 1


if __name__ == "__main__":
    system.exit(main())
