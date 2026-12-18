if x:
    pass
#---
if x: pass
#---
if x:
    a = 1
else:
    b = 2
#---
if x:
    pass
elif y:
    pass
#---
if a:
    pass
elif b:
    pass
elif c:
    pass
else:
    pass
#---
if x: a = 1; b = 2
else: c = 3
#---
if (x): pass
#---
if x := f(): pass
#---
if a and b or not c: pass
#---
while x:
    x -= 1
#---
while x: pass
#---
while chunk := read():
    handle(chunk)
else:
    done()
#---
for i in range(10):
    print(i)
#---
for i in range(10): print(i)
#---
for x in a, b:
    pass
#---
for i, (a, b) in enumerate(pairs):
    pass
#---
for x in items:
    pass
else:
    pass
#---
for (x) in y: pass
#---
for x, in y: pass
#---
for *init, last in seqs: pass
#---
for a.b in y: pass
#---
for c[0] in y: pass
#---
if a:
    if b:
        if c:
            pass
        else:
            pass
    elif d:
        pass
#---
while True:
    if x:
        break
    elif y:
        continue
    else:
        pass
#---
for i in range(3):
    for j in range(3):
        if i == j:
            continue
        print(i, j)
else:
    pass
#---
if x:
    pass

# a comment between statements

if y:
    pass
#---
if very_long_condition_a and \
        very_long_condition_b:
    pass
#---
if (a or
        b):
    pass
