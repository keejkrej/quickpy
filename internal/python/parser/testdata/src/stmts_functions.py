def f():
    pass
#---
def f(): pass
#---
def f(): return 1
#---
def f(x):
    return x
#---
def f(x, y):
    return x + y
#---
def f(x=1, y=2):
    pass
#---
def f(x, y=2, *args, **kwargs):
    pass
#---
def f(a, b, /, c, d, *, e, f):
    pass
#---
def f(a, b=1, /, c=2, *, d, e=3, **kw):
    pass
#---
def f(x, /):
    pass
#---
def f(*, x):
    pass
#---
def f(*args):
    pass
#---
def f(**kwargs):
    pass
#---
def f(x: int) -> str:
    return str(x)
#---
def f(x: int = 0, *args: str, y: "Annotation" = None, **kw: Any) -> None:
    pass
#---
def f(a: list[int], b: dict[str, int] | None = None) -> tuple[int, ...]:
    pass
#---
def f(*args: *Ts) -> None:
    pass
#---
def f(
    a,
    b=1,
    *,
    c,
):
    pass
#---
def f(x) -> "SomeClass":
    """Docstring."""
    return x
#---
@decorator
def f():
    pass
#---
@a.b.c
@d(e, f=1)
@(lambda g: g)
def f():
    pass
#---
@dec
async def f():
    pass
#---
async def f():
    pass
#---
async def f(x: int) -> None:
    await g(x)
#---
async def f():
    async with lock:
        pass
    async for item in gen():
        yield item
#---
def outer():
    def inner():
        pass
    return inner
#---
def f():
    global counter
    counter += 1
    yield counter
#---
def gen():
    x = yield
    y = yield x
    return y
#---
def f(callback=lambda: 0, items=[], mapping={}):
    pass
#---
def f() -> int: return 0
#---
def 日本語の関数(引数):
    return 引数
