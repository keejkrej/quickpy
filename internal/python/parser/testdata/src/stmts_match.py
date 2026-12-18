match x:
    case 1:
        pass
#---
match x:
    case 1: pass
    case 2: pass
#---
match (x):
    case _: pass
#---
match x,:
    case _: pass
#---
match x, y:
    case _: pass
#---
match *x, *y:
    case _: pass
#---
match f(x):
    case _: pass
#---
match subject := f():
    case _: pass
#---
match x:
    case 1 | 2 | 3: pass
#---
match x:
    case -1: pass
    case 1.5: pass
    case 2j: pass
    case -1.5j: pass
    case 1 + 2j: pass
    case -1 - 2j: pass
    case 0x10: pass
#---
match x:
    case "s": pass
    case 'a' "b": pass
    case b"bytes": pass
    case u"u": pass
    case ("implicit"
          "concat"): pass
#---
match x:
    case None: pass
    case True: pass
    case False: pass
#---
match x:
    case name: pass
#---
match x:
    case _: pass
#---
match x:
    case a.b: pass
    case a.b.c.d: pass
#---
match x:
    case (1): pass
    case ((2)): pass
    case (a.b): pass
#---
match x:
    case (): pass
    case []: pass
    case [1]: pass
    case (1,): pass
    case 1,: pass
    case 1, 2: pass
    case 1, 2,: pass
    case [1, 2, 3]: pass
    case [1, 2,]: pass
    case (1, 2): pass
#---
match x:
    case [a, *rest]: pass
    case [*_, last]: pass
    case *init, last: pass
    case *_,: pass
    case (first, *middle, last): pass
#---
match x:
    case {}: pass
    case {1: a}: pass
    case {"key": v, 3.14: w}: pass
    case {-1: a, 1 + 2j: b}: pass
    case {Color.RED: r}: pass
    case {None: n, True: t}: pass
    case {"a": 1, **rest}: pass
    case {**everything}: pass
    case {"a": 1,}: pass
    case {**rest,}: pass
#---
match x:
    case C(): pass
    case C(1): pass
    case C(1, 2): pass
    case C(x=1): pass
    case C(1, 2, x=3, y=4): pass
    case C(1, 2,): pass
    case a.b.C(z=[1, 2]): pass
#---
match x:
    case y as z: pass
    case 1 as one: pass
    case [a] as lst: pass
    case (1 | 2) as num: pass
    case C(1) as inst: pass
#---
match x:
    case 1 | "two" | None | [3] | {4: _} | C(5) | a.b: pass
#---
match x:
    case [(a, b), {"k": c}, C(d, e=[f])]: pass
#---
match x:
    case n if n > 0: pass
    case n if (m := n) < 0: pass
    case _ if x and y: pass
#---
match x:
    case 1:
        a = 1
        b = 2
    case _:
        pass
#---
match x:
    case [1, 2] | (3, 4): pass
#---
match command.split():
    case [action]:
        pass
    case [action, obj]:
        pass
    case [action, *args] if action in allowed:
        pass
    case _:
        raise ValueError("unknown")
#---
match point:
    case Point(x=0, y=0):
        print("origin")
    case Point(x=0, y=y) | Point(x=x, y=0):
        print("axis")
    case Point() as p if p.x == p.y:
        print("diagonal")
#---
match = 1
#---
match(x)
#---
match [1]
#---
match.attr
#---
match = [1]
match[0] = 2
#---
match (x)
#---
case = 1
#---
type = 1
#---
match, y = 1, 2
#---
match: int = 5
#---
match *= 2
#---
if match:
    pass
#---
match if x else y
#---
match match:
    case case: pass
#---
def match(case):
    return case
match x:
    case f"{y}":
        pass
#---
match x:
    case {f"{key}": value}:
        pass
#---
