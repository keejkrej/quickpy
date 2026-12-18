with a:
    pass
#---
with a: pass
#---
with a as b:
    pass
#---
with a, b:
    pass
#---
with a as b, c as d:
    pass
#---
with a as b, c, d as e: pass
#---
with (a):
    pass
#---
with (a, b):
    pass
#---
with (a, b,):
    pass
#---
with (a as b):
    pass
#---
with (a as b, c as d):
    pass
#---
with (a as b, c):
    pass
#---
with (
    open(x) as f,
    open(y) as g,
):
    pass
#---
with (a, b) as c:
    pass
#---
with a as (b, c):
    pass
#---
with a as [b, c]:
    pass
#---
with a as b.c:
    pass
#---
with a as b[0]:
    pass
#---
with (a := open(f)):
    pass
#---
with ():
    pass
#---
with (yield):
    pass
#---
async def f():
    async with a as b:
        pass
#---
try:
    pass
except:
    pass
#---
try: pass
except: pass
#---
try:
    pass
except Exception:
    pass
#---
try:
    pass
except (TypeError, ValueError) as e:
    pass
#---
try:
    pass
except A:
    pass
except B as b:
    pass
except:
    pass
#---
try:
    pass
finally:
    pass
#---
try:
    pass
except E:
    pass
else:
    pass
finally:
    pass
#---
try:
    pass
except* ValueError:
    pass
#---
try:
    pass
except* A as a:
    pass
except* (B, C) as bc:
    pass
else:
    pass
finally:
    pass
#---
try:
    try:
        pass
    except Inner:
        pass
except Outer:
    pass
finally:
    try:
        pass
    finally:
        pass
