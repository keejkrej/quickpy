f()
#---
f(1)
#---
f(1, 2)
#---
f(1, 2,)
#---
f(a=1)
#---
f(a = 1)
#---
f(1, a=2, b=3)
#---
f(*a)
#---
f(**d)
#---
f(a, b=1, *c, **d)
#---
f(*a, b)
#---
f(**a, b=2)
#---
f(x := 1)
#---
f(*a if b else c)
#---
f((a))
#---
f(g(h(x)))
#---
obj.attr
#---
obj.a.b.c
#---
(x).y
#---
obj.method()
#---
obj.method(1).chain(2).more
#---
a[0]
#---
a[-1]
#---
a[i][j]
#---
a[1:2]
#---
a[:]
#---
a[::]
#---
a[::2]
#---
a[1:]
#---
a[:2]
#---
a[1:2:3]
#---
a[1:2:]
#---
a[b:c, d]
#---
a[1:2,]
#---
a[b, c]
#---
a[b,]
#---
a[(1):(2)]
#---
a[x := 1]
#---
a[*b]
#---
a[*b,]
#---
a[x, *y]
#---
a[lambda: 0]
#---
a[x if y else z]
#---
a[x if y else z : 2]
#---
a[b][c].d(e)[f:g]
#---
x.y[0](1, k=2)
#---
f(x for x in y)
#---
f(x async for x in y)
#---
f((x for x in y))
#---
sorted(x for x in y)
#---
f((x for x in y), 2)
#---
(x for x in y).send
#---
await x
#---
await (x)
#---
await x ** 2
#---
await obj.method()
#---
await f()[0].attr
#---
f(await g())
#---
f"{x}".join(y)
#---
"abc".upper()
#---
(1, 2).count(1)
#---
d.get('k', {}).items()
