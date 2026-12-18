package parser

import (
	"strings"
	"testing"
)

func checkLimit(t *testing.T, err error, line, col int, msg string) {
	t.Helper()
	e, ok := err.(*Error)
	if !ok || e.Pos.Line != line || e.Pos.Col != col || e.Msg != msg {
		t.Fatalf("got %v, want parser.Error at %d:%d: %s", err, line, col, msg)
	}
}

func TestTokenLimits(t *testing.T) {
	const complex = "expression or block too complex"
	group := strings.Repeat("(", 200) + "x" + strings.Repeat(")", 200)
	number := strings.Repeat("1", 4300)
	line := strings.Repeat("x,", 8192)
	for _, src := range []string{group, number, line} {
		if _, err := ParseExpr([]byte(src)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Parse([]byte(line + "\n" + line)); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name, src string
		line, col int
		msg       string
	}{
		{"brackets", "[" + group + "]", 1, 200, complex},
		{"logical line", line + "\\\nx", 2, 0, complex},
		{"number", "x + " + number + "1", 1, 4, "numeric literal too long"},
		{"number bytes", "0x" + strings.Repeat("a_", 2149) + "b", 1, 0, "numeric literal too long"},
		// Stop at the limit even when later tokens would fail to lex.
		{"early rejection", strings.Repeat("{", 201) + "'", 1, 200, complex},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse([]byte(tc.src))
			checkLimit(t, err, tc.line, tc.col, tc.msg)
			_, err = ParseExpr([]byte(tc.src))
			checkLimit(t, err, tc.line, tc.col, tc.msg)
		})
	}
}

func TestBlockLimits(t *testing.T) {
	var block strings.Builder
	for i := 0; i < 201; i++ {
		block.WriteString(strings.Repeat(" ", i) + "if x:\n")
		if i == 199 {
			body := block.String() + strings.Repeat(" ", 200)
			if _, err := Parse([]byte(body + "pass")); err != nil {
				t.Fatal(err)
			}
			_, err := Parse([]byte(body + "[x]"))
			checkLimit(t, err, 201, 200, "expression or block too complex")
		}
	}
	_, err := Parse([]byte(block.String() + strings.Repeat(" ", 201) + "pass"))
	checkLimit(t, err, 202, 0, "expression or block too complex")
}

func TestRecursionLimits(t *testing.T) {
	for _, tc := range []struct {
		prefix string
		op     int // byte offset of the recursive operator within prefix
	}{
		{"-", 0}, {"not ", 0}, {"x**", 1}, {"x if x else ", 2}, {"lambda: ", 0},
	} {
		t.Run(tc.prefix, func(t *testing.T) {
			src := strings.Repeat(tc.prefix, 200) + "x"
			if _, err := ParseExpr([]byte(src)); err != nil {
				t.Fatal(err)
			}
			// Share the recursion budget across grammar rules.
			_, err := ParseExpr([]byte("not (" + src + ")"))
			checkLimit(t, err, 1, len("not (")+199*len(tc.prefix)+tc.op, "expression or block too complex")
		})
	}
	chain := "if x: pass\n" + strings.Repeat("elif x: pass\n", 200)
	if _, err := Parse([]byte(chain + chain)); err != nil {
		t.Fatal(err)
	}
	_, err := Parse([]byte(chain + "elif x: pass\n"))
	checkLimit(t, err, 202, 0, "expression or block too complex")
}
