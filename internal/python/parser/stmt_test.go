package parser

import (
	"strings"
	"testing"
)

func mustParseModule(t *testing.T, src string) string {
	t.Helper()
	m, err := Parse([]byte(src))
	if err != nil {
		t.Fatalf("Parse(%q) failed: %v", src, err)
	}
	return dumpStmts(m.Body)
}

func TestStmtShapes(t *testing.T) {
	cases := []struct{ src, want string }{
		// simple statements
		{"pass", "Pass"},
		{"x", "Expr(x)"},
		{"x; y", "Expr(x); Expr(y)"},
		{"x = 1", "Assign(x@S = 1)"},
		{"x = y = 1", "Assign(x@S, y@S = 1)"},
		{"x, y = z", "Assign(Tuple(x@S, y@S)@S = z)"},
		{"[a, b] = c", "Assign(List(a@S, b@S)@S = c)"},
		{"a, *b = c", "Assign(Tuple(a@S, Star(b@S)@S)@S = c)"},
		{"*a = c", "Assign(Star(a@S)@S = c)"},
		{"a.b = 1", "Assign(Attr(a, b)@S = 1)"},
		{"a[0] = 1", "Assign(Sub(a, 0)@S = 1)"},
		{"x = yield", "Assign(x@S = Yield())"},
		{"x = yield y", "Assign(x@S = Yield(y))"},
		{"yield", "Expr(Yield())"},
		{"yield from g", "Expr(YieldFrom(g))"},
		{"x += 1", "AugAssign(x@S Add= 1)"},
		{"x //= 2", "AugAssign(x@S FloorDiv= 2)"},
		{"x @= m", "AugAssign(x@S MatMult= m)"},
		{"x: int", "AnnAssign(x@S: int, simple)"},
		{"x: int = 1", "AnnAssign(x@S: int = 1, simple)"},
		{"(x): int", "AnnAssign(x@S: int)"},
		{"x.y: int", "AnnAssign(Attr(x, y)@S: int)"},
		{"del x", "Del(x@D)"},
		{"del a, b[0],", "Del(a@D, Sub(b, 0)@D)"},
		{"del (a, b)", "Del(Tuple(a@D, b@D)@D)"},
		{"global a, b", "Global(a, b)"},
		{"nonlocal a", "Nonlocal(a)"},
		{"assert x", "Assert(x)"},
		{"assert x, msg", "Assert(x, msg)"},
		{"raise", "Raise()"},
		{"raise E", "Raise(E)"},
		{"raise E from c", "Raise(E from c)"},
		{"return", "Return()"},
		{"return x", "Return(x)"},
		{"return a, b", "Return(Tuple(a, b))"},
		{"break", "Break"},
		{"continue", "Continue"},

		// imports
		{"import a", "Import(a)"},
		{"import a.b.c as d, e", "Import(a.b.c as d, e)"},
		{"from a import b", "From(0:a; b)"},
		{"from ..a.b import c as d, e", "From(2:a.b; c as d, e)"},
		{"from . import x", "From(1:; x)"},
		{"from ... import x", "From(3:; x)"},
		{"from a import *", "From(0:a; *)"},
		{"from a import (b as c,)", "From(0:a; b as c)"},

		// compound statements
		{"if x: pass", "If(x, [Pass])"},
		{"if x: pass\nelse: pass", "If(x, [Pass] else [Pass])"},
		{"if a: pass\nelif b: pass\nelse: pass", "If(a, [Pass] else [If(b, [Pass] else [Pass])])"},
		{"while x: pass\nelse: pass", "While(x, [Pass] else [Pass])"},
		{"while x := f(): pass", "While(NamedExpr(x@S, Call(f; )), [Pass])"},
		{"for i in x: pass\nelse: pass", "For(i@S in x, [Pass] else [Pass])"},
		{"for i, j in x: pass", "For(Tuple(i@S, j@S)@S in x, [Pass])"},
		{"for x in a, b: pass", "For(x@S in Tuple(a, b), [Pass])"},
		{"async def f():\n    async for i in x: pass",
			"AsyncDef(f[], [AsyncFor(i@S in x, [Pass])])"},
		{"with a: pass", "With(a, [Pass])"},
		{"with a as b, c: pass", "With(a as b@S, c, [Pass])"},
		{"with (a, b): pass", "With(a, b, [Pass])"},
		{"with (a, b) as c: pass", "With(Tuple(a, b) as c@S, [Pass])"},
		{"with (a as b, c as d): pass", "With(a as b@S, c as d@S, [Pass])"},
		{"with a as (b, c): pass", "With(a as Tuple(b@S, c@S)@S, [Pass])"},
		{"async def f():\n    async with a as b: pass",
			"AsyncDef(f[], [AsyncWith(a as b@S, [Pass])])"},
		{"try: pass\nexcept: pass", "Try([Pass], except [Pass])"},
		{"try: pass\nexcept (A, B) as e: pass\nelse: pass\nfinally: pass",
			"Try([Pass], except Tuple(A, B) as e [Pass] else [Pass] finally [Pass])"},
		{"try: pass\nfinally: pass", "Try([Pass] finally [Pass])"},
		{"try: pass\nexcept* A: pass\nexcept* B as b: pass",
			"TryStar([Pass], except A [Pass], except B as b [Pass])"},

		// functions and classes
		{"def f(): pass", "Def(f[], [Pass])"},
		{"def f(a, b=1, /, c=2, *args, d, e=3, **kw): pass",
			"Def(f[a, b=1, /, c=2, *args, d, e=3, **kw], [Pass])"},
		{"def f(x: int = 0) -> str: pass", "Def(f[x=0 ann{x: int}] -> str, [Pass])"},
		{"def f(*args: *Ts): pass", "Def(f[*args ann{args: Star(Ts)}], [Pass])"},
		{"@dec\n@mod.attr(arg)\ndef f(): pass",
			"@dec @Call(Attr(mod, attr); arg) Def(f[], [Pass])"},
		{"async def f(): pass", "AsyncDef(f[], [Pass])"},
		{"@dec\nasync def f(): pass", "@dec AsyncDef(f[], [Pass])"},
		{"class C: pass", "Class(C(), [Pass])"},
		{"class C(A, B, metaclass=M, **kw): pass", "Class(C(A, B, metaclass=M, **kw), [Pass])"},
		{"@dec\nclass C: pass", "@dec Class(C(), [Pass])"},

		// PEP 695 / 696
		{"type X = int", "TypeAlias(X@S = int)"},
		{"type X[T] = T", "TypeAlias(X@S[T] = T)"},
		{"type X[T: int, *Ts, **P] = T", "TypeAlias(X@S[T: int, *Ts, **P] = T)"},
		{"type X[T: (int, str) = bool] = T", "TypeAlias(X@S[T: Tuple(int, str) = bool] = T)"},
		{"type X[*Ts = *tuple[int]] = Ts",
			"TypeAlias(X@S[*Ts = Star(Sub(tuple, int))] = Ts)"},
		{"def f[T, **P](): pass", "Def(f[T, **P][], [Pass])"},
		{"class C[T]: pass", "Class(C[T](), [Pass])"},

		// soft keywords used as names
		{"match = 1", "Assign(match@S = 1)"},
		{"match(x)", "Expr(Call(match; x))"},
		{"match[0] = 1", "Assign(Sub(match, 0)@S = 1)"},
		{"match.x", "Expr(Attr(match, x))"},
		{"match, y = z", "Assign(Tuple(match@S, y@S)@S = z)"},
		{"match: int = 1", "AnnAssign(match@S: int = 1, simple)"},
		{"type = 1", "Assign(type@S = 1)"},
		{"type(x)", "Expr(Call(type; x))"},
		{"type[int] = 1", "Assign(Sub(type, int)@S = 1)"},
		{"case = 1", "Assign(case@S = 1)"},

		// match statements
		{"match x:\n    case 1: pass", "Match(x, case MV(1) => [Pass])"},
		{"match x, y:\n    case _: pass", "Match(Tuple(x, y), case MWild => [Pass])"},
		{"match x:\n    case 1 | 2: pass", "Match(x, case MOr(MV(1), MV(2)) => [Pass])"},
		{"match x:\n    case -1 + 2j: pass", "Match(x, case MV(Add(USub(1), 2j)) => [Pass])"},
		{"match x:\n    case 'a' 'b': pass", `Match(x, case MV("ab") => [Pass])`},
		{"match x:\n    case None: pass\n    case True: pass",
			"Match(x, case MSing(None) => [Pass], case MSing(True) => [Pass])"},
		{"match x:\n    case a.b.c: pass", "Match(x, case MV(Attr(Attr(a, b), c)) => [Pass])"},
		{"match x:\n    case y: pass", "Match(x, case MCap(y) => [Pass])"},
		{"match x:\n    case [1, *rest]: pass", "Match(x, case MSeq(MV(1), MStar(rest)) => [Pass])"},
		{"match x:\n    case (1, 2): pass", "Match(x, case MSeq(MV(1), MV(2)) => [Pass])"},
		{"match x:\n    case 1,: pass", "Match(x, case MSeq(MV(1)) => [Pass])"},
		{"match x:\n    case *_,: pass", "Match(x, case MSeq(MStar(_)) => [Pass])"},
		{"match x:\n    case (1): pass", "Match(x, case MV(1) => [Pass])"},
		{"match x:\n    case {1: a, **rest}: pass",
			"Match(x, case MMap(1: MCap(a), **rest) => [Pass])"},
		{"match x:\n    case C(1, k=2) as c if g: pass",
			"Match(x, case MAs(MCls(C; MV(1), k=MV(2)), c) if g => [Pass])"},
	}
	for _, c := range cases {
		got := mustParseModule(t, c.src)
		if got != c.want {
			t.Errorf("Parse(%q):\n got  %s\n want %s", c.src, got, c.want)
		}
	}
}

// TestStmtErrors checks that malformed statements produce position-bearing
// errors (the parser stops at the first error; messages loosely follow
// CPython's).
func TestStmtErrors(t *testing.T) {
	cases := []struct{ src, want string }{
		{"  x = 1", "unexpected indent"},
		{"if x\n    pass", `expected ":"`},
		{"if x:\npass", "expected an indented block"},
		{"x + y = 1", "cannot assign to expression"},
		{"f() = 1", "cannot assign to function call"},
		{"(x := 1) = 2", "cannot assign to named expression"},
		{"a, b: int", "only single target (not tuple) can be annotated"},
		{"[a]: int", "only single target (not list) can be annotated"},
		{"a + b: int", "illegal target for annotation"},
		{"a, b += 1", "illegal expression for augmented assignment"},
		{"f() += 1", "illegal expression for augmented assignment"},
		{"del f()", "cannot delete function call"},
		{"del (*a,)", "cannot delete starred"},
		{"import", `expected "NAME"`},
		{"from import x", "expected module name"},
		{"from a import b,", "trailing comma not allowed without surrounding parentheses"},
		{"global a,", `expected "NAME"`},
		{"def f(x=1, y): pass", "parameter without a default follows parameter with a default"},
		{"def f(**kw, x): pass", "arguments cannot follow var-keyword argument"},
		{"def f(*, /): pass", "/ must be ahead of *"},
		{"class C(x for x in y): pass", `expected ")"`},
		{"try:\n    pass", "expected 'except' or 'finally' block"},
		{"try:\n    pass\nexcept A:\n    pass\nexcept* B:\n    pass",
			"cannot have both 'except' and 'except*' on the same 'try'"},
		{"try:\n    pass\nexcept:\n    pass\nexcept A:\n    pass", "default 'except:' must be last"},
		{"match x:\n    pass", "expected 'case' block"},
		{"match x:\n    case *a: pass", "invalid syntax"},
		{"match x:\n    case 1 + 2: pass", "imaginary number required in complex literal"},
		{"match x:\n    case {x: 1}: pass", "mapping pattern keys may only match literals"},
		{"match x:\n    case C(x=1, 2): pass", "positional patterns follow keyword patterns"},
		{"match x:\n    case x as _: pass", "cannot use '_' as a target"},
		{"type X[*Ts: int] = X", "cannot use bound with TypeVarTuple"},
	}
	for _, c := range cases {
		_, err := Parse([]byte(c.src))
		if err == nil {
			t.Errorf("Parse(%q): expected error containing %q, got none", c.src, c.want)
			continue
		}
		perr, ok := err.(*Error)
		if !ok {
			t.Errorf("Parse(%q): error is %T, want *Error", c.src, err)
			continue
		}
		if perr.Pos.Line < 1 {
			t.Errorf("Parse(%q): error lacks a position: %v", c.src, perr)
		}
		if !strings.Contains(perr.Msg, c.want) {
			t.Errorf("Parse(%q):\n got error %q\n want containing %q", c.src, perr.Msg, c.want)
		}
	}
}

// TestStmtSpans spot-checks statement spans, including the CPython quirk
// that a compound statement's span covers a trailing semicolon.
func TestStmtSpans(t *testing.T) {
	cases := []struct {
		src  string
		want string // "line:col-line:col" of the first statement (0-based cols)
	}{
		{"x = 1", "1:0-1:5"},
		{"x = 1;", "1:0-1:5"},
		{"if x:\n    pass", "1:0-2:8"},
		{"if x: pass;", "1:0-1:11"},
		{"def f(): pass\n", "1:0-1:13"},
		{"@dec\ndef f(): pass", "2:0-2:13"},
		{"async with a: pass", "1:0-1:18"},
		{"try:\n    pass\nfinally:\n    pass", "1:0-4:8"},
		{"match x:\n    case 1: pass", "1:0-2:16"},
	}
	for _, c := range cases {
		m, err := Parse([]byte(c.src))
		if err != nil {
			t.Errorf("Parse(%q) failed: %v", c.src, err)
			continue
		}
		s := m.Body[0]
		got := spanString(s)
		if got != c.want {
			t.Errorf("Parse(%q): span %s, want %s", c.src, got, c.want)
		}
	}
}
