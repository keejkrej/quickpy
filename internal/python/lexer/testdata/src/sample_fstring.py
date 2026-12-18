name = "world"
width = 10
pi = 3.14159
data = {"x": 1}

a = f"plain {name}"
b = f"conv {name!r}"
c = f"spec {pi:.2f}"
d = f"nested spec {pi:{width}.{2}f}"
e = f"reuse {"inner"} done"
g = f"multi {1 +
2} line"
h = f'''triple
{name}
end'''
i = rf"raw {name}"
j = f"{name=}"
k = f"dict {data['x'] if isinstance(data, dict) else 0}"
m = f"\N{BULLET} escape {name}"
n = f"empty and {name}{width} adjacent"
o = f"{f"{name}"} nested"
p = f"cont\
inues {name}"
q = f"esc {{literal}} {name} {{{width}}}"
