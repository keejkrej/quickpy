[x for x in y]
#---
(x for x in y)
#---
{x for x in y}
#---
{k: v for k, v in items}
#---
[x for x in y if a]
#---
[x for x in y if a if b]
#---
[x for x in y for z in w]
#---
[x async for x in y]
#---
[x async for x in y for z in w]
#---
(x async for x in y if x > 0)
#---
{x: y async for x, y in pairs}
#---
[x for x, in y]
#---
[x for x, y in z]
#---
[x for (x, y) in z]
#---
[x for [a, b] in y]
#---
[x for x.a in y]
#---
[0 for a[i] in y]
#---
[0 for () in y]
#---
[x for *a, b in y]
#---
[x for a, *b in y]
#---
[x for *a in y]
#---
[x for x in y if (z := x)]
#---
[(x, y) for x in a for y in b]
#---
[[y for y in x] for x in z]
#---
{k: [v for v in vs] for k, vs in d.items()}
#---
(x + 1 for x in (y * 2 for y in z))
#---
[x for x in a if x != b if x > c for y in x]
#---
[e for f().x in y]
#---
[e for a().b[c] in y]
#---
sum(x * y for x, y in pairs)
#---
[x
 for x in y
 if x]
#---
[x for x in y if x in z]
#---
{x async for x in y}
