import asyncio
from dataclasses import dataclass


type Vector = list[float]


def first[T](items: list[T]) -> T:
    return items[0]


@dataclass
class Point[T]:
    x: T
    y: T


def classify(command: str, point: Point[int]) -> str:
    match command.split():
        case ["go", direction]:
            return direction
        case ["look", *rest] if rest:
            return " ".join(rest)
        case {"action": action}:
            return action
        case _:
            return "unknown"


async def fetch(urls: list[str]) -> list[str]:
    results: list[str] = []
    async with asyncio.timeout(5):
        for url in urls:
            results.append(url)
    while (chunk := next(iter(urls), None)) is not None:
        results.append(chunk)
        break
    return results


matrix = [[1, 2], [3, 4]]
transposed = [row[::-1] for row in matrix]
head, *tail = [x for x in range(10) if x % 2]
apply = lambda f, v: f(v)
sliced = matrix[0][1:2]
step = list(range(10))[::2]
total = 1 + \
    2
nested = {frozenset({1, 2}): [i async for i in aiter()]}  # type: ignore
mask = ~0 ^ 0b1 | 1 << 3 & 0xF >> 1
