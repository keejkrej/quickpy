lambda: 0
#---
lambda x: x
#---
lambda x, y: x + y
#---
lambda x,: x
#---
lambda x=1: x
#---
lambda x, y=2: x
#---
lambda x, y=2, z=3: x
#---
lambda *args: args
#---
lambda **kw: kw
#---
lambda *args, **kw: 0
#---
lambda x, *args: 0
#---
lambda x, **kw: 0
#---
lambda x, *, y: 0
#---
lambda x, *, y=1: 0
#---
lambda *, x: x
#---
lambda x, /: x
#---
lambda x, /, y: 0
#---
lambda x=1, /: 0
#---
lambda x, /, y=1, *args, z=2, **kw: 0
#---
lambda x, y=2, *a, b, c=3, **k: 0
#---
lambda x, *, y, z=1, **kw: 0
#---
lambda a, b, /, c, d, *, e, f: 0
#---
lambda x: lambda y: x + y
#---
lambda x: x if x else 0
#---
(lambda x: x)(1)
#---
lambda x=(1, 2): x
#---
lambda x=[1]: x
#---
sorted(xs, key=lambda v: v.name)
#---
lambda: (yield)
#---
lambda x = 1, *, y = 2: 0
#---
lambda: 0 if x else y
#---
a if b else lambda: 0
#---
f(k=lambda: 0)
#---
a[1:lambda: 0]
#---
{lambda: 0: 1}
