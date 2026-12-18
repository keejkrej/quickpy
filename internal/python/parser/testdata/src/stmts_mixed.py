"""Module docstring."""

from __future__ import annotations

import sys
from typing import Any

__all__ = ["Config", "load"]

DEFAULT_TIMEOUT: float = 30.0
_registry: dict[str, type] = {}


class ConfigError(ValueError):
    """Raised when a config file is malformed."""


class Config:
    """A parsed configuration."""

    def __init__(self, data: dict[str, Any], *, strict: bool = False) -> None:
        self.data = data
        self.strict = strict

    @classmethod
    def from_file(cls, path: str) -> "Config":
        with open(path, encoding="utf-8") as f:
            raw = f.read()
        return cls(parse(raw))

    def __getitem__(self, key: str) -> Any:
        try:
            return self.data[key]
        except KeyError as e:
            if self.strict:
                raise ConfigError(f"missing key: {key!r}") from e
            return None


def load(path, *, defaults=None):
    cfg = Config.from_file(path)
    if defaults:
        for k, v in defaults.items():
            cfg.data.setdefault(k, v)
    return cfg


async def watch(path, callback):
    async with open_watcher(path) as w:
        async for event in w:
            match event:
                case {"type": "modified", "path": p} if p == path:
                    await callback(load(p))
                case {"type": "deleted"}:
                    break
                case _:
                    continue


if __name__ == "__main__":
    try:
        config = load(sys.argv[1])
    except (IndexError, ConfigError) as exc:
        print(f"error: {exc}", file=sys.stderr)
        sys.exit(1)
    else:
        print(config.data)
    finally:
        cleanup()
#---
def process(items):
    results = []
    for i, item in enumerate(items):
        if not item:
            continue
        value = item.strip() \
            .lower()
        results.append((i, value))
    total = sum(
        weight * count
        for weight, count in results
        if count > 0
    )
    return results, total
#---
class Visitor:
    def visit(self, node):
        method = getattr(self, f"visit_{type(node).__name__}", None)
        if method is None:
            return self.generic_visit(node)
        return method(node)

    def generic_visit(self, node):
        for child in node.children:
            self.visit(child)


def walk(root):
    stack = [root]
    while stack:
        node = stack.pop()
        yield node
        stack.extend(reversed(node.children))
#---
x = 1 if a else 2 if b else 3
y = [i**2 for i in range(10) if i % 2]
z = {k: v for k, v in pairs}
w = {frozenset({1, 2}): (a, b) for a, b in items}
matrix[i][j], matrix[j][i] = matrix[j][i], matrix[i][j]
counts[key] = counts.get(key, 0) + 1
flag = not (a and b) or c
first, *middle, last = values
del middle[0], middle[-1]
assert len(values) >= 2, f"need at least 2, got {len(values)}"
