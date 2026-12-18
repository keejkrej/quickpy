pass
#---
x = 1
#---
x = y = z = f()
#---
x, y = y, x
#---
(a, b), c = d
#---
[a, b] = c
#---
*head, tail = items
#---
a, *rest = items
#---
x = *a,
#---
x = *a
#---
*a,
#---
a.b = 1
#---
a[0] = 1
#---
a.b.c[d].e = value
#---
(x) = 1
#---
x = yield
#---
x = yield value
#---
x = yield from gen()
#---
yield
#---
yield x, y
#---
yield from g()
#---
x += 1
#---
x -= 1
#---
x *= 2
#---
x /= 2
#---
x //= 2
#---
x %= 2
#---
x **= 2
#---
x <<= 1
#---
x >>= 1
#---
x &= mask
#---
x |= flags
#---
x ^= bits
#---
x @= m
#---
(a) += 1
#---
a.b += 1
#---
a[i] += yield
#---
x: int
#---
x: int = 1
#---
(x): int
#---
x.y: str = "s"
#---
x[0]: List[int]
#---
x: Final = {"a": 1}
#---
x: tuple[int, ...] = yield
#---
del x
#---
del a, b
#---
del a, b,
#---
del (a, b)
#---
del (a)
#---
del [a, b]
#---
del a.b, c[0]
#---
del ()
#---
global a
#---
global a, b, c
#---
nonlocal x
#---
nonlocal x, y
#---
assert x
#---
assert x, "message"
#---
assert (a, b)
#---
assert x == 1, f"got {x}"
#---
raise
#---
raise ValueError
#---
raise ValueError("bad")
#---
raise exc from cause
#---
raise ValueError("bad") from None
#---
return
#---
return 1
#---
return a, b
#---
return (a, b)
#---
return *a, *b
#---
break
#---
continue
#---
a = 1; b = 2
#---
a = 1; b = 2;
#---
pass; pass; pass
#---
x = 1 ; y = 2 ;
#---
f()
#---
x
#---
x, y
#---
x,
#---
-x + y
#---
print("hello")
#---
"""A docstring."""
#---
"""Docstring."""
x = 1
"trailing string"
#---
x = (
    1 +
    2
)
#---
long_value = \
    1
#---
if True:
    pass
#---
lambda: 0
#---
(x := 10)
#---
not x
