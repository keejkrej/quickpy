package bytecode

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func compile(t *testing.T, src string) []Function {
	t.Helper()
	p, err := Compile(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, fn := range p.Functions {
		for i, in := range fn.Code {
			if in.Line < 1 {
				t.Fatalf("%s pc %d: missing source line", fn.Name, i)
			}
			switch in.Op {
			case Jump, JumpFalse, JumpTrue, Next:
				if in.Arg < 0 || in.Arg >= len(fn.Code) {
					t.Fatalf("%s pc %d: bad branch target %d", fn.Name, i, in.Arg)
				}
			}
		}
	}
	return p.Functions
}

func TestLoopExits(t *testing.T) {
	code := compile(t, `for i in range(10):
    if i == 0:
        continue
    while i:
        break
    break
else:
    done = True
return i`)[0].Code
	// Exhaustion enters else. The inner break leaves the outer iterator
	// intact; the outer break pops it and skips else.
	for i, want := range map[int]Instruction{
		3:  {Op: Iter, Line: 1},
		4:  {Op: Next, Line: 1, Arg: 18},
		9:  {Op: JumpFalse, Line: 2, Arg: 11},
		10: {Op: Jump, Line: 3, Arg: 4},
		12: {Op: JumpFalse, Line: 4, Arg: 15},
		13: {Op: Jump, Line: 5, Arg: 15},
		14: {Op: Jump, Line: 4, Arg: 11},
		15: {Op: Pop, Line: 6},
		16: {Op: Jump, Line: 6, Arg: 20},
		17: {Op: Jump, Line: 1, Arg: 4},
		18: {Op: True, Line: 8},
		20: {Op: Load, Line: 9, Text: "i"},
	} {
		if !reflect.DeepEqual(code[i], want) {
			t.Errorf("pc %d: got %+v, want %+v", i, code[i], want)
		}
	}
}

func TestEvaluationOrder(t *testing.T) {
	for _, tt := range []struct {
		src  string
		want []Instruction
	}{
		{`x, a[i] = {"a": [0xff, 1_0.5], "b": (True, False)}`, []Instruction{
			{Op: String, Text: "a"}, {Op: Int, Text: "255"}, {Op: Float, Text: "10.5"}, {Op: List, Arg: 2},
			{Op: String, Text: "b"}, {Op: True}, {Op: False}, {Op: Tuple, Arg: 2}, {Op: Dict, Arg: 2},
			{Op: Unpack, Arg: 2}, {Op: Store, Text: "x"}, {Op: Load, Text: "a"}, {Op: Load, Text: "i"}, {Op: SetItem},
		}},
		{`return a and b or await c()`, []Instruction{
			{Op: Load, Text: "a"}, {Op: Dup}, {Op: JumpFalse, Arg: 5}, {Op: Pop}, {Op: Load, Text: "b"},
			{Op: Dup}, {Op: JumpTrue, Arg: 11}, {Op: Pop}, {Op: Load, Text: "c"}, {Op: Call}, {Op: Await}, {Op: Return},
		}},
		{`a = b = 'a\x21' "\u00e9\n"`, []Instruction{
			{Op: String, Text: "a!é\n"}, {Op: Dup}, {Op: Store, Text: "a"}, {Op: Store, Text: "b"},
		}},
		{`a += -x * y`, []Instruction{
			{Op: Load, Text: "a"}, {Op: Load, Text: "x"}, {Op: Unary, Text: "-"},
			{Op: Load, Text: "y"}, {Op: Binary, Text: "*"}, {Op: InPlace, Text: "+"}, {Op: Store, Text: "a"},
		}},
		{`from asyncio import sleep as delay`, []Instruction{
			{Op: Import, Text: "asyncio"}, {Op: Attr, Text: "sleep"}, {Op: Store, Text: "delay"},
		}},
		{`return -9223372036854775808`, []Instruction{
			{Op: Int, Text: "-9223372036854775808"}, {Op: Return},
		}},
	} {
		t.Run(tt.src, func(t *testing.T) {
			code := compile(t, tt.src)[0].Code
			want := append(tt.want, Instruction{Op: None}, Instruction{Op: Return})
			for i := range want {
				want[i].Line = 1
			}
			if !reflect.DeepEqual(code, want) {
				t.Fatalf("got %+v, want %+v", code, want)
			}
		})
	}
}

func TestAugmentedAssignment(t *testing.T) {
	for _, target := range []string{"a", "a[i]"} {
		for _, op := range []string{"+", "-", "*", "/", "//", "%", "**", "<<", ">>", "|", "^", "&"} {
			src := fmt.Sprintf("%s %s= x %s y", target, op, op)
			t.Run(src, func(t *testing.T) {
				var ops []Instruction
				for _, in := range compile(t, src)[0].Code {
					if in.Op == Binary || in.Op == InPlace {
						ops = append(ops, in)
					}
				}
				want := []Instruction{{Op: Binary, Text: op, Line: 1}, {Op: InPlace, Text: op, Line: 1}}
				if !reflect.DeepEqual(ops, want) {
					t.Fatalf("got %+v, want %+v", ops, want)
				}
			})
		}
	}
}

func TestEvaluateCallsOnce(t *testing.T) {
	code := compile(t, `data()[key()] += await value()
return low() <= mid() < high()`)[0].Code
	var calls []string
	for i, in := range code {
		if in.Op == Call {
			calls = append(calls, code[i-1].Text)
		}
	}
	if strings.Join(calls, ",") != "data,key,value,low,mid,high" {
		t.Fatal(calls)
	}
}

func TestBranchesAndSourceLines(t *testing.T) {
	f := compile(t, "def choose(x):\r\n    if x:\r\n        return\r\n    else:\r\n        return 2 if y else 3\r\n")
	if len(f) != 2 || f[1].Name != "choose" || f[1].Async {
		t.Fatal(f)
	}
	code := f[1].Code
	if code[1].Op != JumpFalse || code[code[1].Arg].Text != "y" ||
		code[2].Op != None || code[3].Op != Return || code[3].Line != 3 ||
		code[6].Op != JumpFalse || code[code[6].Arg].Text != "3" ||
		code[7].Text != "2" || code[8].Op != Jump || code[code[8].Arg].Op != Return {
		t.Fatalf("incorrect conditional branches: %+v", code)
	}
	for _, src := range []string{
		"pass\rpass\r#\x00", "pass\nif False:\n    import os", "def f():\n    return 1\n    yield 2",
		"print(1)\npass\nif x", "if True:\n    pass\nelif False: raise Error",
	} {
		p, err := Compile(src)
		if p != nil || err == nil || !strings.HasPrefix(err.Error(), "line 3:") {
			t.Errorf("%q: want error on line 3, got %v", src, err)
		}
	}
}

func TestAsyncModule(t *testing.T) {
	f := compile(t, `import quickpy as qp
async def main(x):
    return await qp.call("tool", value=x)
qp.run(main(42))`)
	want := []Function{
		{Name: "<module>", Code: []Instruction{
			{Op: Import, Text: "quickpy", Line: 1}, {Op: Store, Text: "qp", Line: 1},
			{Op: FunctionRef, Arg: 1, Line: 2}, {Op: Store, Text: "main", Line: 2},
			{Op: Load, Text: "qp", Line: 4}, {Op: Attr, Text: "run", Line: 4},
			{Op: Load, Text: "main", Line: 4}, {Op: Int, Text: "42", Line: 4},
			{Op: Call, Arg: 1, Line: 4}, {Op: Call, Arg: 1, Line: 4}, {Op: Pop, Line: 4},
			{Op: None, Line: 4}, {Op: Return, Line: 4},
		}},
		{Name: "main", Async: true, Params: []string{"x"}, Code: []Instruction{
			{Op: Load, Text: "qp", Line: 3}, {Op: Attr, Text: "call", Line: 3},
			{Op: String, Text: "tool", Line: 3}, {Op: Load, Text: "x", Line: 3},
			{Op: Call, Arg: 2, Names: []string{"value"}, Line: 3},
			{Op: Await, Line: 3}, {Op: Return, Line: 3},
			{Op: None, Line: 3}, {Op: Return, Line: 3},
		}},
	}
	if !reflect.DeepEqual(f, want) {
		t.Fatalf("got %+v, want %+v", f, want)
	}
}

func TestRejectWholeModule(t *testing.T) {
	for _, src := range []string{
		"if True:\npass", "if True:\n    pass\n  else: pass",
		"return (", "x =", "return ]", "    x = 1", "x = 01", "x = '\\xZZ'",
		"pass\x00", "x = '\x00'", "x = '\xff'", `x = "\ud800"`,
		"def f(a,a): pass", "def f(x=call()): pass", "def f(*args): pass",
		"def f(x: bad): pass", "def f() -> bad: pass", "def f[T](): pass",
		"def f(): await fn()", "def f():\n    def g(): pass",
		"break", "continue", "f(x=1, 2)", "f(x=1, x=2)", "f(**kwargs)", "f(*args)",
		"import os", "import quickpy.fs", "from asyncio import *", "from .quickpy import run",
		"class C: pass", "raise Error", "yield x", "if False: assert x",
		"return 1; del a", "def f(): return lambda: 0", "async for x in it: pass",
		"x[0:1]", "x.y = z", "x = {**d}", "a, *b = x", "x = [i for i in a]",
		"x = b'hi'", "x = f'{value}'", "x = 2j", "x = ...", "x = a @ b",
		"x = 1e1000", "x = 9223372036854775808", "__debug__ = 1", "@foo\ndef f(): pass",
		"def f():\n    return 3\n    import os", "while x:\n    def f(): break",
	} {
		t.Run(src, func(t *testing.T) {
			p, err := Compile("await quickpy.call('must_not_run')\n" + src)
			if p != nil || err == nil || !strings.Contains(err.Error(), "line ") || strings.Contains(err.Error(), "line 1:") {
				t.Fatalf("want line-specific error after line 1 and nil program, got %+v, %v", p, err)
			}
		})
	}
}

func TestParserBounds(t *testing.T) {
	for i, src := range []string{
		strings.Repeat("(", 201) + "0" + strings.Repeat(")", 201),
		strings.Repeat("1", 4301),
		strings.Repeat("-", 16385) + "1",
		// These would otherwise pass lowering: small value, shallow tree.
		strings.Repeat("0", 4301),
		strings.Repeat("pass;", 8192) + "pass",
	} {
		if p, err := Compile("pass\n" + src); p != nil || err == nil || !strings.Contains(err.Error(), "line 2:") {
			t.Errorf("case %d: expected error on line 2, got %v", i, err)
		}
	}
	compile(t, strings.Repeat("(", 200)+"0"+strings.Repeat(")", 200))
	compile(t, fmt.Sprintf("x = %q\nreturn x", strings.Repeat("(", 500)))
}

func TestCompilerDepth(t *testing.T) {
	// One statement, 198 operators and a leaf fill the 200-node budget.
	// Siblings must get the same budget, even in a wide expression.
	chain := "x" + strings.Repeat(".y", 198)
	compile(t, chain+"\n"+chain)
	compile(t, "a[0] += "+chain)
	compile(t, "["+strings.Repeat("x,", 500)+"]")

	for _, tt := range []struct {
		name string
		src  string
		line int
	}{
		{"attribute", chain + ".y", 1},
		{"unreachable", "return 0\r\n1" + strings.Repeat("+1", 4000), 2},
		{"unused function", "def f():\n    return " + chain, 2},
		{"unpacking", strings.Repeat("[", 199) + "x" + strings.Repeat("]", 199) + " = y", 1},
		{"augmented target", chain + "[0] += y", 1},
		{"elif", "if x: pass\n" + strings.Repeat("elif x: pass\n", 199), 200},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p, err := Compile(tt.src)
			want := fmt.Sprintf("line %d: expression or block too complex", tt.line)
			if p != nil || err == nil || err.Error() != want {
				t.Fatalf("want nil program and %q, got program=%t, err=%v", want, p != nil, err)
			}
		})
	}
}

func FuzzCompile(f *testing.F) {
	for _, src := range []string{"", "def f(x): return x", "await f()", "a[b] += 1", "f'{x}'", "if True:\n  pass"} {
		f.Add(src)
	}
	f.Fuzz(func(t *testing.T, src string) {
		p, err := Compile(src)
		if err != nil {
			if p != nil || !strings.Contains(err.Error(), "line ") {
				t.Fatalf("partial program or missing line: %v", err)
			}
			return
		}
		if len(p.Functions) == 0 || p.Functions[0].Name != "<module>" {
			t.Fatal("missing entry point")
		}
	})
}
