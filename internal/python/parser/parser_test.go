package parser

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/keejkrej/quickpy/internal/python/ast"
)

func mustParse(t *testing.T, src string) ast.Expr {
	t.Helper()
	e, err := ParseExpr([]byte(src))
	if err != nil {
		t.Fatalf("ParseExpr(%q) failed: %v", src, err)
	}
	return e
}

func TestExprShapes(t *testing.T) {
	cases := []struct{ src, want string }{
		// atoms and operators
		{"x", "x"},
		{"None", "None"},
		{"True", "True"},
		{"...", "..."},
		{"a + b", "Add(a, b)"},
		{"a + b * c", "Add(a, Mult(b, c))"},
		{"(a + b) * c", "Mult(Add(a, b), c)"},
		{"a - b - c", "Sub(Sub(a, b), c)"},
		{"a / b // c % d @ e", "MatMult(Mod(FloorDiv(Div(a, b), c), d), e)"},
		{"a | b ^ c & d << e", "BitOr(a, BitXor(b, BitAnd(c, LShift(d, e))))"},
		{"-x", "USub(x)"},
		{"+x", "UAdd(x)"},
		{"~x", "Invert(x)"},
		{"-2**2", "USub(Pow(2, 2))"},
		{"2**-1", "Pow(2, USub(1))"},
		{"2**3**4", "Pow(2, Pow(3, 4))"},
		{"not x", "Not(x)"},
		{"not a == b", "Not(Compare(a Eq b))"},
		{"a < b <= c", "Compare(a Lt b LtE c)"},
		{"a is not b", "Compare(a IsNot b)"},
		{"a is b", "Compare(a Is b)"},
		{"x not in y", "Compare(x NotIn y)"},
		{"x in y", "Compare(x In y)"},
		{"a != b > c >= d", "Compare(a NotEq b Gt c GtE d)"},
		{"a and b", "And(a, b)"},
		{"a or b or c", "Or(a, b, c)"},
		{"a and b or c", "Or(And(a, b), c)"},
		{"a if b else c", "IfExp(b, a, c)"},
		{"a if b else c if d else e", "IfExp(b, a, IfExp(d, c, e))"},
		{"(x := 1)", "NamedExpr(x@S, 1)"},
		{"await x ** 2", "Pow(Await(x), 2)"},

		// displays
		{"()", "Tuple()"},
		{"(x,)", "Tuple(x)"},
		{"x, y", "Tuple(x, y)"},
		{"(*a, *b)", "Tuple(Star(a), Star(b))"},
		{"(x)", "x"},
		{"[]", "List()"},
		{"[1, 2]", "List(1, 2)"},
		{"[*a, b]", "List(Star(a), b)"},
		{"{1, 2}", "Set(1, 2)"},
		{"{*a}", "Set(Star(a))"},
		{"{}", "Dict()"},
		{"{1: 2, **d}", "Dict(1: 2, **d)"},
		{"{**a, 1: 2}", "Dict(**a, 1: 2)"},

		// primaries
		{"obj.a.b", "Attr(Attr(obj, a), b)"},
		{"(x).y", "Attr(x, y)"},
		{"f()", "Call(f; )"},
		{"f(1, a=2, *b, **c)", "Call(f; 1, Star(b), a=2, **c)"},
		{"f(x := 1)", "Call(f; NamedExpr(x@S, 1))"},
		{"a[0]", "Sub(a, 0)"},
		{"a[1:2]", "Sub(a, Slice(1:2:))"},
		{"a[:]", "Sub(a, Slice(::))"},
		{"a[::2]", "Sub(a, Slice(::2))"},
		{"a[1:2, 3]", "Sub(a, Tuple(Slice(1:2:), 3))"},
		{"a[*b]", "Sub(a, Tuple(Star(b)))"},
		{"a[x := 1]", "Sub(a, NamedExpr(x@S, 1))"},
		{"a[lambda: 0]", "Sub(a, Lambda([], 0))"},

		// comprehensions
		{"[x for x in y]", "ListComp(x, for x@S in y)"},
		{"(x for x in y)", "GenExp(x, for x@S in y)"},
		{"{x for x in y}", "SetComp(x, for x@S in y)"},
		{"{k: v for k, v in y}", "DictComp(k: v, for Tuple(k@S, v@S)@S in y)"},
		{"[x for x in y if a if b]", "ListComp(x, for x@S in y if a if b)"},
		{"[x async for x in y for z in w]", "ListComp(x, async for x@S in y, for z@S in w)"},
		{"[x for x.a in y]", "ListComp(x, for Attr(x, a)@S in y)"},
		{"[0 for a[i] in y]", "ListComp(0, for Sub(a, i)@S in y)"},
		{"[x for *a, b in y]", "ListComp(x, for Tuple(Star(a@S)@S, b@S)@S in y)"},
		// A lone starred target is valid at ast.parse level (compile-time error only).
		{"[x for *a in y]", "ListComp(x, for Star(a@S)@S in y)"},
		{"f(x for x in y)", "Call(f; GenExp(x, for x@S in y))"},

		// lambda
		{"lambda: 0", "Lambda([], 0)"},
		{"lambda: 0 if x else y", "Lambda([], IfExp(x, 0, y))"},
		{"a if b else lambda: 0", "IfExp(b, a, Lambda([], 0))"},
		{"f(k=lambda: 0)", "Call(f; k=Lambda([], 0))"},
		{"a[1:lambda: 0]", "Sub(a, Slice(1:Lambda([], 0):))"},
		{"lambda x, y=1: x", "Lambda([x, y=1], x)"},
		{"lambda x, /, y: 0", "Lambda([x, /, y], 0)"},
		{"lambda x, *, y=1, **k: 0", "Lambda([x, *, y=1, **k], 0)"},
		{"lambda x, *a, b, **k: 0", "Lambda([x, *a, b, **k], 0)"},

		// yield / await
		{"(yield)", "Yield()"},
		{"(yield 5)", "Yield(5)"},
		{"(yield x, y)", "Yield(Tuple(x, y))"},
		{"(yield from g())", "YieldFrom(Call(g; ))"},
		{"await f()", "Await(Call(f; ))"},

		// strings
		{`"a" "b"`, `"ab"`},
		{`b"x" b"y"`, `b"xy"`},
		{`"a\n\x41"`, `"a\nA"`},
		{`r"\n"`, `"\\n"`},
		{`"\N{BULLET}"`, `"•"`},
		{`f"a{x!r}b"`, `Join("a", FV(x, !r), "b")`},
		{`f"{x:>{w}}"`, `Join(FV(x, spec=Join(">", FV(w))))`},
		{`f"{x=}"`, `Join("x=", FV(x, !r))`},
		{`f"{x=:>5}"`, `Join("x=", FV(x, spec=Join(">5")))`},
		{`f"a" "b"`, `Join("ab")`},
		{`"a" f"{x}" "c"`, `Join("a", FV(x), "c")`},

		// numbers
		{"42", "42"},
		{"0xff", "255"},
		{"1_000", "1000"},
		{"123456789012345678901234567890", "123456789012345678901234567890"},
		{"1.5", "1.5"},
		{"1e400", "+Inf"},
		{"2.5j", "2.5j"},
	}
	for _, c := range cases {
		got := dumpExpr(mustParse(t, c.src))
		if got != c.want {
			t.Errorf("ParseExpr(%q):\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}

func spanString(n ast.Node) string {
	return fmt.Sprintf("%d:%d-%d:%d",
		n.Pos().Line, n.Pos().Col, n.End().Line, n.End().Col)
}

// TestSpans checks the spans of top-level nodes, in particular how
// parentheses are absorbed by enclosing productions but not by inner nodes
// (matching CPython's ast positions; the golden tests cover this
// exhaustively).
func TestSpans(t *testing.T) {
	cases := []struct{ src, want string }{
		{"x", "1:0-1:1"},
		{"(x)", "1:1-1:2"},       // group is transparent
		{"(a) + b", "1:0-1:7"},   // enclosing BinOp starts at '('
		{"c + (a)", "1:0-1:7"},   // and ends after ')'
		{"x,", "1:0-1:2"},        // trailing comma included
		{"x , y ,", "1:0-1:7"},   //
		{"(x,)", "1:0-1:4"},      // parenthesized tuple includes parens
		{"(x := 1)", "1:1-1:7"},  // walrus keeps a tight span
		{"(yield 5)", "1:1-1:8"}, //
		{"(a if b\nelse c)", "1:1-2:6"},
		{"'''a\nb'''", "1:0-2:4"},
	}
	for _, c := range cases {
		if got := spanString(mustParse(t, c.src)); got != c.want {
			t.Errorf("ParseExpr(%q): span %s, want %s", c.src, got, c.want)
		}
	}
}

func TestNestedSpans(t *testing.T) {
	// f(x for x in y): the generator expression reuses the call parentheses.
	call := mustParse(t, "f(x for x in y)").(*ast.Call)
	if got := spanString(call.Args[0]); got != "1:1-1:15" {
		t.Errorf("genexp span = %s, want 1:1-1:15", got)
	}
	// Attribute after parenthesized value starts at '('.
	attr := mustParse(t, "(x).y").(*ast.Attribute)
	if got := spanString(attr); got != "1:0-1:5" {
		t.Errorf("attribute span = %s, want 1:0-1:5", got)
	}
	if got := spanString(attr.Value); got != "1:1-1:2" {
		t.Errorf("attribute value span = %s, want 1:1-1:2", got)
	}
	// Slice node spans from lower (or ':') to the last slice token.
	sub := mustParse(t, "a[(1):(2)]").(*ast.Subscript)
	if got := spanString(sub.Slice); got != "1:2-1:9" {
		t.Errorf("slice span = %s, want 1:2-1:9", got)
	}
	// Keyword nodes span "name=value" and "**value".
	call = mustParse(t, "f(a=1, **d)").(*ast.Call)
	if got := spanString(call.Keywords[0]); got != "1:2-1:5" {
		t.Errorf("keyword span = %s, want 1:2-1:5", got)
	}
	if got := spanString(call.Keywords[1]); got != "1:7-1:10" {
		t.Errorf("**keyword span = %s, want 1:7-1:10", got)
	}
	// Debug '=' text and merged constants inside f-strings.
	join := mustParse(t, `f"a{x=}"`).(*ast.JoinedStr)
	if got := spanString(join.Values[0]); got != "1:2-1:6" {
		t.Errorf("debug constant span = %s, want 1:2-1:6", got)
	}
	// {{ }} escapes extend the constant span over the skipped brace.
	join = mustParse(t, `f"{{{x}}}"`).(*ast.JoinedStr)
	if got := spanString(join.Values[0]); got != "1:2-1:4" {
		t.Errorf("escaped-brace constant span = %s, want 1:2-1:4", got)
	}
}

// TestDebugTextNormalization: the {expr=} debug text drops comments (keeping
// their newline) and normalizes newlines, like CPython's tokenizer, while
// the node span still covers the raw source region.
func TestDebugTextNormalization(t *testing.T) {
	join := mustParse(t, "f\"\"\"{(x # hi\n)=}\"\"\"").(*ast.JoinedStr)
	c := join.Values[0].(*ast.Constant)
	if c.Value != "(x \n)=" {
		t.Errorf("debug text = %q, want %q", c.Value, "(x \n)=")
	}
	if got := spanString(c); got != "1:5-2:2" {
		t.Errorf("debug text span = %s, want 1:5-2:2", got)
	}

	join = mustParse(t, "f\"\"\"{(x\r\n)=}\"\"\"").(*ast.JoinedStr)
	c = join.Values[0].(*ast.Constant)
	if c.Value != "(x\n)=" {
		t.Errorf("CRLF debug text = %q, want %q", c.Value, "(x\n)=")
	}

	// A '#' inside a string literal is not a comment.
	join = mustParse(t, `f'{("#x")=}'`).(*ast.JoinedStr)
	c = join.Values[0].(*ast.Constant)
	if c.Value != `("#x")=` {
		t.Errorf("hash-in-string debug text = %q, want %q", c.Value, `("#x")=`)
	}
}

func TestConstantRawAndKind(t *testing.T) {
	c := mustParse(t, `"a" \
  'b'`).(*ast.Constant)
	if c.Value != "ab" {
		t.Errorf("value = %q, want %q", c.Value, "ab")
	}
	if c.Raw != "\"a\" \\\n  'b'" {
		t.Errorf("raw = %q", c.Raw)
	}

	u := mustParse(t, `u"a" "b"`).(*ast.Constant)
	if u.Kind != "u" || u.Value != "ab" {
		t.Errorf("u-string: kind=%q value=%q", u.Kind, u.Value)
	}
	if k := mustParse(t, `"a" u"b"`).(*ast.Constant).Kind; k != "" {
		t.Errorf("kind = %q, want empty (u prefix not on first segment)", k)
	}
	if k := mustParse(t, `U"a"`).(*ast.Constant).Kind; k != "" {
		t.Errorf("kind = %q, want empty for uppercase U prefix", k)
	}

	n := mustParse(t, "1_2.5e1_0").(*ast.Constant)
	if n.Raw != "1_2.5e1_0" || n.Value != 12.5e10 {
		t.Errorf("number: raw=%q value=%v", n.Raw, n.Value)
	}
}

func TestSurrogateEscapes(t *testing.T) {
	c := mustParse(t, `"\ud800"`).(*ast.Constant)
	got := c.Value.(string)
	if got != "\xed\xa0\x80" {
		t.Errorf("surrogate escape = %x, want eda080 (WTF-8)", got)
	}
}

func TestParseErrors(t *testing.T) {
	cases := []struct {
		src        string
		wantPos    string // "line:col", 0-based col like token.Position
		wantSubstr string
	}{
		{"x := 1", "1:2", "invalid syntax"},
		{"*a,", "1:0", "invalid syntax"},
		{"(*a)", "1:1", "cannot use starred expression here"},
		{"(x.y := 1)", "1:1", "cannot use assignment expressions with attribute"},
		{"f(b=1, x)", "1:7", "positional argument follows keyword argument"},
		{"f(**a, *b)", "1:7", "iterable argument unpacking follows keyword argument unpacking"},
		{"f(x for x in y, 2)", "1:2", "Generator expression must be parenthesized"},
		{"[*a for a in b]", "1:1", "iterable unpacking cannot be used in comprehension"},
		{"{**a for a in b}", "1:1", "dict unpacking cannot be used in dict comprehension"},
		{"[x for f() in y]", "1:7", "cannot assign to function call"},
		// lambda binds loosest: it is not an atom and cannot be an operand.
		{"+lambda: 0", "1:1", "invalid syntax"},
		{"a + lambda: 0", "1:4", "invalid syntax"},
		{"a ** lambda: 0", "1:5", "invalid syntax"},
		{"await lambda: 0", "1:6", "invalid syntax"},
		{"not lambda: 0", "1:4", "invalid syntax"},
		{"a or lambda: 0", "1:5", "invalid syntax"},
		{"[x for x in lambda: 0]", "1:12", "invalid syntax"},
		{"lambda *: 0", "1:8", "named arguments must follow bare *"},
		{"lambda x=1, y: 0", "1:12", "parameter without a default follows parameter with a default"},
		{"lambda **k, x: 0", "1:12", "arguments cannot follow var-keyword argument"},
		{"a if b", "1:6", "expected 'else'"},
		{"a[]", "1:2", "invalid syntax"},
		{"x  y", "1:3", "invalid syntax"},
		{"1 +", "1:3", "invalid syntax"},
		{"  x", "1:0", "unexpected indent"},
		{`b"x" "y"`, "1:5", "cannot mix bytes and nonbytes literals"},
		{`"x" b"y"`, "1:4", "cannot mix bytes and nonbytes literals"},
		{`f"{x!z}"`, "1:5", "invalid conversion character"},
		{`"\N{NO SUCH NAME XYZ}"`, "1:0", "unknown Unicode character name"},
		{`"\x4g"`, "1:0", "truncated \\xXX escape"},
		{`"\U00110000"`, "1:0", "illegal Unicode character"},
		{`b"é"`, "1:0", "bytes can only contain ASCII literal characters"},
		{"yield x", "1:0", "invalid syntax"},
		{"t'x'", "1:0", "t-string literals are not supported"},
	}
	for _, c := range cases {
		_, err := ParseExpr([]byte(c.src))
		if err == nil {
			t.Errorf("ParseExpr(%q): expected error containing %q, got none", c.src, c.wantSubstr)
			continue
		}
		perr, ok := err.(*Error)
		if !ok {
			t.Errorf("ParseExpr(%q): error type %T, want *parser.Error", c.src, err)
			continue
		}
		if !strings.Contains(perr.Msg, c.wantSubstr) {
			t.Errorf("ParseExpr(%q): error %q does not contain %q", c.src, perr.Msg, c.wantSubstr)
		}
		if got := fmt.Sprintf("%d:%d", perr.Pos.Line, perr.Pos.Col); got != c.wantPos {
			t.Errorf("ParseExpr(%q): error at %s, want %s (%s)", c.src, got, c.wantPos, perr.Msg)
		}
	}
}

// TestTruncatedInputs feeds every byte-prefix of the corpus to both parser
// entry points: they may fail, but must never panic.
func TestTruncatedInputs(t *testing.T) {
	srcs, err := filepath.Glob(filepath.Join("testdata", "src", "*.py"))
	if err != nil || len(srcs) == 0 {
		t.Fatal("no corpus files")
	}
	for _, path := range srcs {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, chunk := range splitChunks(string(data)) {
			for i := 0; i <= len(chunk); i++ {
				func() {
					defer func() {
						if r := recover(); r != nil {
							t.Fatalf("panic on %q: %v", chunk[:i], r)
						}
					}()
					src := []byte(chunk[:i])
					_, _ = Parse(src)
					_, _ = ParseExpr(src)
				}()
			}
		}
	}
}

// TestSpanContract spot-checks that every node span is well-formed
// (start <= end, positive lines) across the corpus.
func TestSpanContract(t *testing.T) {
	check := func(t *testing.T, src string, n ast.Node) {
		s := n.Pos()
		e := n.End()
		if s.Line < 1 || e.Line < s.Line || (s.Line == e.Line && e.Col < s.Col) ||
			s.Offset > e.Offset || e.Offset > len(src) {
			t.Errorf("bad span %s for %T in %q", spanString(n), n, src)
		}
	}
	srcs, _ := filepath.Glob(filepath.Join("testdata", "src", "*.py"))
	for _, path := range srcs {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		exec := strings.HasPrefix(filepath.Base(path), "stmts_")
		for _, chunk := range splitChunks(string(data)) {
			var root ast.Node
			if exec {
				m, err := Parse([]byte(chunk))
				if err != nil {
					t.Fatalf("%s: %v", path, err)
				}
				root = m
			} else {
				e, err := ParseExpr([]byte(chunk))
				if err != nil {
					t.Fatalf("%s: %v", path, err)
				}
				root = e
			}
			walkForTest(root, func(n ast.Node) { check(t, chunk, n) })
		}
	}
}

// walkForTest visits n and all its child nodes.
func walkForTest(n ast.Node, visit func(ast.Node)) {
	if n == nil {
		return
	}
	visit(n)
	visitExprs := func(es []ast.Expr) {
		for _, e := range es {
			if e != nil {
				walkForTest(e, visit)
			}
		}
	}
	switch x := n.(type) {
	case *ast.BoolOp:
		visitExprs(x.Values)
	case *ast.NamedExpr:
		walkForTest(x.Target, visit)
		walkForTest(x.Value, visit)
	case *ast.BinOp:
		walkForTest(x.Left, visit)
		walkForTest(x.Right, visit)
	case *ast.UnaryOp:
		walkForTest(x.Operand, visit)
	case *ast.Lambda:
		walkForTest(x.Args, visit)
		walkForTest(x.Body, visit)
	case *ast.IfExp:
		walkForTest(x.Test, visit)
		walkForTest(x.Body, visit)
		walkForTest(x.OrElse, visit)
	case *ast.Dict:
		visitExprs(x.Keys)
		visitExprs(x.Values)
	case *ast.Set:
		visitExprs(x.Elts)
	case *ast.ListComp:
		walkForTest(x.Elt, visit)
		for _, g := range x.Generators {
			walkForTest(g, visit)
		}
	case *ast.SetComp:
		walkForTest(x.Elt, visit)
		for _, g := range x.Generators {
			walkForTest(g, visit)
		}
	case *ast.DictComp:
		walkForTest(x.Key, visit)
		walkForTest(x.Value, visit)
		for _, g := range x.Generators {
			walkForTest(g, visit)
		}
	case *ast.GeneratorExp:
		walkForTest(x.Elt, visit)
		for _, g := range x.Generators {
			walkForTest(g, visit)
		}
	case *ast.Await:
		walkForTest(x.Value, visit)
	case *ast.Yield:
		if x.Value != nil {
			walkForTest(x.Value, visit)
		}
	case *ast.YieldFrom:
		walkForTest(x.Value, visit)
	case *ast.Compare:
		walkForTest(x.Left, visit)
		visitExprs(x.Comparators)
	case *ast.Call:
		walkForTest(x.Func, visit)
		visitExprs(x.Args)
		for _, kw := range x.Keywords {
			walkForTest(kw, visit)
		}
	case *ast.FormattedValue:
		walkForTest(x.Value, visit)
		if x.FormatSpec != nil {
			walkForTest(x.FormatSpec, visit)
		}
	case *ast.JoinedStr:
		visitExprs(x.Values)
	case *ast.Attribute:
		walkForTest(x.Value, visit)
	case *ast.Subscript:
		walkForTest(x.Value, visit)
		walkForTest(x.Slice, visit)
	case *ast.Starred:
		walkForTest(x.Value, visit)
	case *ast.List:
		visitExprs(x.Elts)
	case *ast.Tuple:
		visitExprs(x.Elts)
	case *ast.Slice:
		if x.Lower != nil {
			walkForTest(x.Lower, visit)
		}
		if x.Upper != nil {
			walkForTest(x.Upper, visit)
		}
		if x.Step != nil {
			walkForTest(x.Step, visit)
		}
	case *ast.Comprehension:
		walkForTest(x.Target, visit)
		walkForTest(x.Iter, visit)
		visitExprs(x.Ifs)
	case *ast.Arguments:
		for _, a := range x.PosOnlyArgs {
			walkForTest(a, visit)
		}
		for _, a := range x.Args {
			walkForTest(a, visit)
		}
		if x.VarArg != nil {
			walkForTest(x.VarArg, visit)
		}
		for _, a := range x.KwOnlyArgs {
			walkForTest(a, visit)
		}
		visitExprs(x.KwDefaults)
		if x.KwArg != nil {
			walkForTest(x.KwArg, visit)
		}
		visitExprs(x.Defaults)
	case *ast.Arg:
		walkForTest(x.Annotation, visit)
	case *ast.Keyword:
		walkForTest(x.Value, visit)

	case *ast.Module:
		visitStmts(x.Body, visit)
	case *ast.FunctionDef:
		walkForTest(x.Args, visit)
		visitStmts(x.Body, visit)
		visitExprs(x.DecoratorList)
		walkForTest(x.Returns, visit)
		visitTypeParams(x.TypeParams, visit)
	case *ast.AsyncFunctionDef:
		walkForTest(x.Args, visit)
		visitStmts(x.Body, visit)
		visitExprs(x.DecoratorList)
		walkForTest(x.Returns, visit)
		visitTypeParams(x.TypeParams, visit)
	case *ast.ClassDef:
		visitExprs(x.Bases)
		for _, kw := range x.Keywords {
			walkForTest(kw, visit)
		}
		visitStmts(x.Body, visit)
		visitExprs(x.DecoratorList)
		visitTypeParams(x.TypeParams, visit)
	case *ast.Return:
		walkForTest(x.Value, visit)
	case *ast.Delete:
		visitExprs(x.Targets)
	case *ast.Assign:
		visitExprs(x.Targets)
		walkForTest(x.Value, visit)
	case *ast.TypeAlias:
		walkForTest(x.Name, visit)
		visitTypeParams(x.TypeParams, visit)
		walkForTest(x.Value, visit)
	case *ast.AugAssign:
		walkForTest(x.Target, visit)
		walkForTest(x.Value, visit)
	case *ast.AnnAssign:
		walkForTest(x.Target, visit)
		walkForTest(x.Annotation, visit)
		walkForTest(x.Value, visit)
	case *ast.For:
		walkForTest(x.Target, visit)
		walkForTest(x.Iter, visit)
		visitStmts(x.Body, visit)
		visitStmts(x.OrElse, visit)
	case *ast.AsyncFor:
		walkForTest(x.Target, visit)
		walkForTest(x.Iter, visit)
		visitStmts(x.Body, visit)
		visitStmts(x.OrElse, visit)
	case *ast.While:
		walkForTest(x.Test, visit)
		visitStmts(x.Body, visit)
		visitStmts(x.OrElse, visit)
	case *ast.If:
		walkForTest(x.Test, visit)
		visitStmts(x.Body, visit)
		visitStmts(x.OrElse, visit)
	case *ast.With:
		for _, it := range x.Items {
			walkForTest(it, visit)
		}
		visitStmts(x.Body, visit)
	case *ast.AsyncWith:
		for _, it := range x.Items {
			walkForTest(it, visit)
		}
		visitStmts(x.Body, visit)
	case *ast.Match:
		walkForTest(x.Subject, visit)
		for _, c := range x.Cases {
			walkForTest(c, visit)
		}
	case *ast.Raise:
		walkForTest(x.Exc, visit)
		walkForTest(x.Cause, visit)
	case *ast.Try:
		visitStmts(x.Body, visit)
		for _, h := range x.Handlers {
			walkForTest(h, visit)
		}
		visitStmts(x.OrElse, visit)
		visitStmts(x.FinalBody, visit)
	case *ast.TryStar:
		visitStmts(x.Body, visit)
		for _, h := range x.Handlers {
			walkForTest(h, visit)
		}
		visitStmts(x.OrElse, visit)
		visitStmts(x.FinalBody, visit)
	case *ast.Assert:
		walkForTest(x.Test, visit)
		walkForTest(x.Msg, visit)
	case *ast.Import:
		for _, a := range x.Names {
			walkForTest(a, visit)
		}
	case *ast.ImportFrom:
		for _, a := range x.Names {
			walkForTest(a, visit)
		}
	case *ast.ExprStmt:
		walkForTest(x.Value, visit)

	case *ast.ExceptHandler:
		walkForTest(x.Type, visit)
		visitStmts(x.Body, visit)
	case *ast.WithItem:
		walkForTest(x.ContextExpr, visit)
		walkForTest(x.OptionalVars, visit)
	case *ast.MatchCase:
		walkForTest(x.Pattern, visit)
		walkForTest(x.Guard, visit)
		visitStmts(x.Body, visit)

	case *ast.MatchValue:
		walkForTest(x.Value, visit)
	case *ast.MatchSequence:
		visitPatterns(x.Patterns, visit)
	case *ast.MatchMapping:
		visitExprs(x.Keys)
		visitPatterns(x.Patterns, visit)
	case *ast.MatchClass:
		walkForTest(x.Cls, visit)
		visitPatterns(x.Patterns, visit)
		visitPatterns(x.KwdPatterns, visit)
	case *ast.MatchAs:
		walkForTest(x.Pattern, visit)
	case *ast.MatchOr:
		visitPatterns(x.Patterns, visit)

	case *ast.TypeVar:
		walkForTest(x.Bound, visit)
		walkForTest(x.DefaultValue, visit)
	case *ast.ParamSpec:
		walkForTest(x.DefaultValue, visit)
	case *ast.TypeVarTuple:
		walkForTest(x.DefaultValue, visit)
	}
}

func visitStmts(ss []ast.Stmt, visit func(ast.Node)) {
	for _, s := range ss {
		walkForTest(s, visit)
	}
}

func visitPatterns(ps []ast.Pattern, visit func(ast.Node)) {
	for _, pat := range ps {
		walkForTest(pat, visit)
	}
}

func visitTypeParams(tps []ast.TypeParam, visit func(ast.Node)) {
	for _, tp := range tps {
		walkForTest(tp, visit)
	}
}
