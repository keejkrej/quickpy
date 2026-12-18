functools.reduce(operator.add, [x ** 2 for x in range(10)], 0)
#---
{k: v for k, v in sorted(d.items(), key=lambda kv: kv[1], reverse=True)}
#---
(a.b.c[d].e(f, *g, h=i, **j) if k else l)[m:n:o]
#---
[y for x in data if x.ok for y in x.items if y not in seen]
#---
f"{obj.name:>{width}}: {value:.{precision}f} ({ratio:.1%})"
#---
await asyncio.gather(*(fetch(u) for u in urls), return_exceptions=True)
#---
(lambda f: (lambda x: f(lambda v: x(x)(v)))(lambda x: f(lambda v: x(x)(v))))
#---
{'name': user.name, 'tags': [t.lower() for t in user.tags], **extra}
#---
x.method(a)[b].attr(c, d=e).final[1:2, ..., ::-1]
#---
not (a or b) and (c if d else e) == -f ** 2 % g
#---
(yield from (x async for x in aiter() if await check(x)))
#---
b"header" b"\x00\x01" + payload[4:] * 2
#---
"prefix" f"{a!r:^{n}}" "suffix" f"tail{b=}"
#---
matrix[i][j] < matrix[j][i] <= threshold != limit
#---
d.setdefault(k, []).append((v1, v2) if cond else [v1, v2])
#---
{
    "key": [
        e
        for e in source
        if pred(e)
    ],
    **defaults,
}
#---
call(
    positional,
    *unpacked,
    keyword=value,
    **rest,
)
#---
(first := get())and(second := use(first))
#---
data[key1][key2:key3][... if flag else slice(None)]
#---
-x.y[z]**2
#---
(await a).b(c)[d]
#---
l[fn(x)+1 :: step or 1]
#---
{s for s in strings if s} | {b"" and b"x"} ^ frozenset()
