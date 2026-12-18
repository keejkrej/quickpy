package lexer

import (
	"strings"
	"testing"

	"github.com/keejkrej/quickpy/internal/python/token"
)

func lex(t *testing.T, src string) []token.Token {
	t.Helper()
	toks, _, err := Tokenize([]byte(src))
	if err != nil {
		t.Fatalf("Tokenize(%q) failed: %v", src, err)
	}
	return toks
}

func kinds(toks []token.Token) []token.Kind {
	out := make([]token.Kind, len(toks))
	for i, tok := range toks {
		out[i] = tok.Kind
	}
	return out
}

func assertKinds(t *testing.T, src string, want ...token.Kind) {
	t.Helper()
	got := kinds(lex(t, src))
	if len(got) != len(want) {
		t.Fatalf("%q:\n got %v\nwant %v", src, got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("%q: token %d = %v, want %v\n got %v\nwant %v", src, i, got[i], want[i], got, want)
		}
	}
}

func assertLexError(t *testing.T, src, wantSubstr string) {
	t.Helper()
	_, _, err := Tokenize([]byte(src))
	if err == nil {
		t.Fatalf("Tokenize(%q): expected error containing %q, got none", src, wantSubstr)
	}
	if !strings.Contains(err.Error(), wantSubstr) {
		t.Fatalf("Tokenize(%q): error %q does not contain %q", src, err, wantSubstr)
	}
}

func TestSimpleAssignment(t *testing.T) {
	assertKinds(t, "x = 1\n",
		token.Name, token.Eq, token.Number, token.Newline, token.EndMarker)
}

func TestKeywordsAndSoftKeywords(t *testing.T) {
	// Hard keywords get their own kinds.
	assertKinds(t, "if x and not y:\n    pass\n",
		token.KwIf, token.Name, token.KwAnd, token.KwNot, token.Name, token.Colon, token.Newline,
		token.Indent, token.KwPass, token.Newline,
		token.Dedent, token.EndMarker)

	// Soft keywords (match, case, type) stay NAME.
	toks := lex(t, "match x:\n    case 1:\n        pass\n")
	if toks[0].Kind != token.Name || toks[0].Lit != "match" {
		t.Errorf("match should lex as NAME, got %v", toks[0])
	}
}

func TestIndentDedent(t *testing.T) {
	src := "def f():\n    if x:\n        y\n    z\na\n"
	assertKinds(t, src,
		token.KwDef, token.Name, token.LParen, token.RParen, token.Colon, token.Newline,
		token.Indent, token.KwIf, token.Name, token.Colon, token.Newline,
		token.Indent, token.Name, token.Newline,
		token.Dedent, token.Name, token.Newline,
		token.Dedent, token.Name, token.Newline,
		token.EndMarker)
}

func TestDedentAtEOF(t *testing.T) {
	assertKinds(t, "if x:\n    pass",
		token.KwIf, token.Name, token.Colon, token.Newline,
		token.Indent, token.KwPass, token.Newline,
		token.Dedent, token.EndMarker)
}

func TestMultipleDedents(t *testing.T) {
	src := "if a:\n    if b:\n        if c:\n            x\ny\n"
	toks := lex(t, src)
	dedents := 0
	for _, tok := range toks {
		if tok.Kind == token.Dedent {
			dedents++
		}
	}
	if dedents != 3 {
		t.Errorf("expected 3 dedents, got %d in %v", dedents, kinds(toks))
	}
}

func TestBlankAndCommentLines(t *testing.T) {
	src := "x = 1\n\n   \n# comment only\ny = 2\n"
	assertKinds(t, src,
		token.Name, token.Eq, token.Number, token.Newline,
		token.Name, token.Eq, token.Number, token.Newline,
		token.EndMarker)
}

func TestCommentSideChannel(t *testing.T) {
	l, err := New([]byte("x = 1  # trailing\n# full line\ny = 2\n"))
	if err != nil {
		t.Fatal(err)
	}
	for {
		tok, err := l.Next()
		if err != nil {
			t.Fatal(err)
		}
		if tok.Kind == token.EndMarker {
			break
		}
	}
	comments := l.Comments()
	if len(comments) != 2 {
		t.Fatalf("expected 2 comments, got %d: %v", len(comments), comments)
	}
	if comments[0].Text != "# trailing" {
		t.Errorf("comment 0 = %q", comments[0].Text)
	}
	if comments[1].Text != "# full line" {
		t.Errorf("comment 1 = %q", comments[1].Text)
	}
	if comments[1].Span.Start.Line != 2 {
		t.Errorf("comment 1 line = %d, want 2", comments[1].Span.Start.Line)
	}
}

func TestImplicitLineContinuation(t *testing.T) {
	// No NEWLINE inside brackets; no INDENT for continuation lines.
	assertKinds(t, "x = (1 +\n     2)\n",
		token.Name, token.Eq, token.LParen, token.Number, token.Plus,
		token.Number, token.RParen, token.Newline, token.EndMarker)

	assertKinds(t, "d = {\n    'a': 1,\n}\n",
		token.Name, token.Eq, token.LBrace,
		token.String, token.Colon, token.Number, token.Comma,
		token.RBrace, token.Newline, token.EndMarker)
}

func TestExplicitLineContinuation(t *testing.T) {
	assertKinds(t, "x = 1 + \\\n    2\n",
		token.Name, token.Eq, token.Number, token.Plus, token.Number,
		token.Newline, token.EndMarker)

	assertLexError(t, "x = 1 \\z\n", "line continuation")
	assertLexError(t, "x = 1 \\", "unexpected EOF")
}

func TestTabSpaceInconsistency(t *testing.T) {
	// Space-indented block followed by a tab-indented line at an ambiguous level.
	assertLexError(t, "if x:\n        a\n\tb\n", "tabs")
}

func TestUnindentMismatch(t *testing.T) {
	assertLexError(t, "if x:\n        a\n    b\n", "unindent")
}

func TestNumbers(t *testing.T) {
	valid := []string{
		"0", "7", "1234567890", "1_000_000",
		"0x_ff", "0Xdead_BEEF", "0o777", "0O_17", "0b1010", "0B_1_0",
		"3.14", ".5", "5.", "1_0.0_1", "0.0", "00.5", "000",
		"1e10", "1E+10", "1e-10", "1.5e3", ".5e3", "1_0e1_0",
		"1j", "1J", "3.14j", "1e10j", ".5j",
	}
	for _, num := range valid {
		toks := lex(t, num+"\n")
		if toks[0].Kind != token.Number || toks[0].Lit != num {
			t.Errorf("%q: got %v", num, toks[0])
		}
	}

	invalid := []string{
		"0x", "0o", "0b", "0xg", "0b2", "0o8",
		"1_", "1__0", "_ is fine but 0_ is not: skip",
		"0123", "1e", "1e+", "1.a", "1if",
	}
	for _, num := range invalid {
		if strings.Contains(num, "skip") {
			continue
		}
		if _, _, err := Tokenize([]byte(num + "\n")); err == nil {
			t.Errorf("%q: expected error, got none", num)
		}
	}

	// "1 if" with a space is fine.
	assertKinds(t, "x = 1 if y else 2\n",
		token.Name, token.Eq, token.Number, token.KwIf, token.Name,
		token.KwElse, token.Number, token.Newline, token.EndMarker)

	// "089" style leading zeros rejected, but 0 followed by dot is fine.
	assertLexError(t, "x = 089\n", "leading zeros")
}

func TestStrings(t *testing.T) {
	cases := []string{
		`"hello"`, `'hello'`, `""`, `''`,
		`"it's"`, `'say "hi"'`,
		`'a\'b'`, `"a\"b"`, `'a\\'`,
		`r'raw\n'`, `R"raw"`, `b'bytes'`, `B"bytes"`, `u'text'`,
		`rb'both'`, `bR'both'`, `Rb'both'`, `br'both'`,
		`'''triple'''`, `"""triple"""`,
		"'''multi\nline'''", `'''with "quotes" inside'''`,
		`''''quad at start'''`, `r'\''`,
	}
	for _, s := range cases {
		toks := lex(t, "x = "+s+"\n")
		if toks[2].Kind != token.String {
			t.Errorf("%q: token 2 = %v, want STRING", s, toks[2])
			continue
		}
		if toks[2].Lit != s {
			t.Errorf("%q: Lit = %q", s, toks[2].Lit)
		}
	}

	assertLexError(t, "x = 'unterminated\n", "unterminated string")
	assertLexError(t, "x = '''never closed\n\n", "unterminated string")
}

func TestFStringBasic(t *testing.T) {
	assertKinds(t, `x = f"a{b}c"`+"\n",
		token.Name, token.Eq,
		token.FStringStart, token.FStringMiddle, token.LBrace, token.Name,
		token.RBrace, token.FStringMiddle, token.FStringEnd,
		token.Newline, token.EndMarker)

	// Empty f-string, no middles.
	assertKinds(t, `f""`+"\n",
		token.FStringStart, token.FStringEnd, token.Newline, token.EndMarker)

	// Expression only.
	assertKinds(t, `f"{x}"`+"\n",
		token.FStringStart, token.LBrace, token.Name, token.RBrace,
		token.FStringEnd, token.Newline, token.EndMarker)
}

func TestFStringConversionAndSpec(t *testing.T) {
	// f"{x!r:>{w}}" -> conversion + nested replacement field in the spec.
	// As in CPython, a zero-width MIDDLE precedes the closing '}' of a spec
	// that ends with a nested field.
	assertKinds(t, `f"{x!r:>{w}}"`+"\n",
		token.FStringStart, token.LBrace, token.Name, token.Exclamation, token.Name,
		token.Colon, token.FStringMiddle, token.LBrace, token.Name, token.RBrace,
		token.FStringMiddle, token.RBrace, token.FStringEnd,
		token.Newline, token.EndMarker)

	// Spec without nesting: f"{x:>10}"
	assertKinds(t, `f"{x:>10}"`+"\n",
		token.FStringStart, token.LBrace, token.Name, token.Colon,
		token.FStringMiddle, token.RBrace, token.FStringEnd,
		token.Newline, token.EndMarker)

	// Empty spec still emits a zero-width MIDDLE (CPython behavior).
	assertKinds(t, `f"{x:}"`+"\n",
		token.FStringStart, token.LBrace, token.Name, token.Colon,
		token.FStringMiddle, token.RBrace, token.FStringEnd,
		token.Newline, token.EndMarker)

	// Walrus-lookalike: ':' at depth 0 always starts the spec (as in CPython).
	assertKinds(t, `f"{x:=10}"`+"\n",
		token.FStringStart, token.LBrace, token.Name, token.Colon,
		token.FStringMiddle, token.RBrace, token.FStringEnd,
		token.Newline, token.EndMarker)

	// Parenthesized walrus is an expression.
	assertKinds(t, `f"{(x:=10)}"`+"\n",
		token.FStringStart, token.LBrace, token.LParen, token.Name, token.ColonEq,
		token.Number, token.RParen, token.RBrace, token.FStringEnd,
		token.Newline, token.EndMarker)

	// Dict subscript inside a field: ':' inside brackets is a plain colon.
	assertKinds(t, `f"{d['k']}"`+"\n",
		token.FStringStart, token.LBrace, token.Name, token.LBracket, token.String,
		token.RBracket, token.RBrace, token.FStringEnd,
		token.Newline, token.EndMarker)
}

func TestFStringQuoteReuse(t *testing.T) {
	// PEP 701: same quote can be reused inside the replacement field.
	assertKinds(t, `f"{"inner"}"`+"\n",
		token.FStringStart, token.LBrace, token.String, token.RBrace,
		token.FStringEnd, token.Newline, token.EndMarker)
}

func TestFStringNested(t *testing.T) {
	// f-string inside f-string.
	assertKinds(t, `f"{f"{x}"}"`+"\n",
		token.FStringStart, token.LBrace,
		token.FStringStart, token.LBrace, token.Name, token.RBrace, token.FStringEnd,
		token.RBrace, token.FStringEnd,
		token.Newline, token.EndMarker)
}

func TestFStringEscapedBraces(t *testing.T) {
	// CPython splits middles at brace escapes: the first brace belongs to
	// the preceding middle, the second is skipped (a one-column gap).
	src := `f"a{{b}}c"` + "\n"
	assertKinds(t, src,
		token.FStringStart, token.FStringMiddle, token.FStringMiddle,
		token.FStringMiddle, token.FStringEnd, token.Newline, token.EndMarker)
	toks := lex(t, src)
	for i, want := range []string{"a{", "b}", "c"} {
		if got := toks[1+i].Lit; got != want {
			t.Errorf("middle %d Lit = %q, want %q", i, got, want)
		}
	}
	// Gap check: 'a{' covers cols 2-4, second '{' at col 4 is skipped.
	if toks[1].Span.End.Col != 4 || toks[2].Span.Start.Col != 5 {
		t.Errorf("escape gap: middle0 end %d, middle1 start %d, want 4 and 5",
			toks[1].Span.End.Col, toks[2].Span.Start.Col)
	}
}

func TestFStringMultilineExpression(t *testing.T) {
	// PEP 701 allows newlines inside replacement fields even in
	// single-quoted f-strings.
	assertKinds(t, "x = f\"{1 +\n2}\"\n",
		token.Name, token.Eq,
		token.FStringStart, token.LBrace, token.Number, token.Plus, token.Number,
		token.RBrace, token.FStringEnd, token.Newline, token.EndMarker)
}

func TestFStringMultilineComment(t *testing.T) {
	assertKinds(t, "f\"{# comment\nx}\"\n",
		token.FStringStart, token.LBrace, token.Name, token.RBrace,
		token.FStringEnd, token.Newline, token.EndMarker)
}

func TestFStringTriple(t *testing.T) {
	assertKinds(t, "f'''a\nb{x}c\nd'''\n",
		token.FStringStart, token.FStringMiddle, token.LBrace, token.Name,
		token.RBrace, token.FStringMiddle, token.FStringEnd,
		token.Newline, token.EndMarker)
}

func TestFStringSelfDocumenting(t *testing.T) {
	// f"{x=}" lexes '=' as a regular token.
	assertKinds(t, `f"{x=}"`+"\n",
		token.FStringStart, token.LBrace, token.Name, token.Eq, token.RBrace,
		token.FStringEnd, token.Newline, token.EndMarker)
}

func TestFStringEscapeN(t *testing.T) {
	// \N{...} is a named escape, not a replacement field. As in CPython, the
	// middle is split right after it (no gap).
	src := `f"\N{BULLET} {x}"` + "\n"
	assertKinds(t, src,
		token.FStringStart, token.FStringMiddle, token.FStringMiddle,
		token.LBrace, token.Name, token.RBrace, token.FStringEnd,
		token.Newline, token.EndMarker)
	toks := lex(t, src)
	if toks[1].Lit != `\N{BULLET}` || toks[2].Lit != " " {
		t.Errorf("middles = %q, %q", toks[1].Lit, toks[2].Lit)
	}

	// ...but in a raw f-string it IS a replacement field.
	assertKinds(t, `rf"\N{x}"`+"\n",
		token.FStringStart, token.FStringMiddle, token.LBrace, token.Name,
		token.RBrace, token.FStringEnd, token.Newline, token.EndMarker)
}

func TestFStringErrors(t *testing.T) {
	assertLexError(t, `f"a}b"`+"\n", "single '}'")
	assertLexError(t, `f"{x`+"\n", "unterminated f-string")
	assertLexError(t, `f"abc`+"\n", "unterminated f-string")
	assertLexError(t, `f"{x)}"`+"\n", "f-string: unmatched ')'")
}

func TestTString(t *testing.T) {
	assertKinds(t, `t"a{b}c"`+"\n",
		token.TStringStart, token.TStringMiddle, token.LBrace, token.Name,
		token.RBrace, token.TStringMiddle, token.TStringEnd,
		token.Newline, token.EndMarker)
}

func TestOperators(t *testing.T) {
	src := "x = a + b - c * d ** e / f // g % h @ i\n"
	assertKinds(t, src,
		token.Name, token.Eq, token.Name, token.Plus, token.Name, token.Minus,
		token.Name, token.Star, token.Name, token.DoubleStar, token.Name,
		token.Slash, token.Name, token.DoubleSlash, token.Name, token.Percent,
		token.Name, token.At, token.Name, token.Newline, token.EndMarker)

	src = "a << b >> c & d | e ^ f ~ g < h > i <= j >= k == l != m\n"
	assertKinds(t, src,
		token.Name, token.LShift, token.Name, token.RShift, token.Name,
		token.Amper, token.Name, token.VBar, token.Name, token.Caret,
		token.Name, token.Tilde, token.Name, token.Lt, token.Name,
		token.Gt, token.Name, token.LtEq, token.Name, token.GtEq,
		token.Name, token.EqEq, token.Name, token.NotEq, token.Name,
		token.Newline, token.EndMarker)
}

func TestAugmentedAssignments(t *testing.T) {
	ops := map[string]token.Kind{
		"+=": token.PlusEq, "-=": token.MinusEq, "*=": token.StarEq,
		"/=": token.SlashEq, "//=": token.DoubleSlashEq, "%=": token.PercentEq,
		"@=": token.AtEq, "&=": token.AmperEq, "|=": token.VBarEq,
		"^=": token.CaretEq, "<<=": token.LShiftEq, ">>=": token.RShiftEq,
		"**=": token.DoubleStarEq,
	}
	for op, kind := range ops {
		assertKinds(t, "x "+op+" 1\n",
			token.Name, kind, token.Number, token.Newline, token.EndMarker)
	}
}

func TestPunctuation(t *testing.T) {
	assertKinds(t, "def f(x: int = 1, *args, **kw) -> None: ...\n",
		token.KwDef, token.Name, token.LParen, token.Name, token.Colon, token.Name,
		token.Eq, token.Number, token.Comma, token.Star, token.Name, token.Comma,
		token.DoubleStar, token.Name, token.RParen, token.RArrow, token.KwNone,
		token.Colon, token.Ellipsis, token.Newline, token.EndMarker)

	assertKinds(t, "x[1:2, ..., a:b:c]\n",
		token.Name, token.LBracket, token.Number, token.Colon, token.Number,
		token.Comma, token.Ellipsis, token.Comma, token.Name, token.Colon,
		token.Name, token.Colon, token.Name, token.RBracket,
		token.Newline, token.EndMarker)

	assertKinds(t, "a = 1; b = 2\n",
		token.Name, token.Eq, token.Number, token.Semi,
		token.Name, token.Eq, token.Number, token.Newline, token.EndMarker)
}

func TestWalrus(t *testing.T) {
	assertKinds(t, "if (n := len(a)) > 10:\n    pass\n",
		token.KwIf, token.LParen, token.Name, token.ColonEq, token.Name,
		token.LParen, token.Name, token.RParen, token.RParen, token.Gt, token.Number,
		token.Colon, token.Newline, token.Indent, token.KwPass, token.Newline,
		token.Dedent, token.EndMarker)
}

func TestTypeParams(t *testing.T) {
	// PEP 695 syntax lexes with plain brackets; 'type' is a soft keyword.
	toks := lex(t, "type Alias[T] = list[T]\n")
	if toks[0].Kind != token.Name || toks[0].Lit != "type" {
		t.Errorf("'type' should lex as NAME, got %v", toks[0])
	}
	assertKinds(t, "def first[T](l: list[T]) -> T:\n    return l[0]\n",
		token.KwDef, token.Name, token.LBracket, token.Name, token.RBracket,
		token.LParen, token.Name, token.Colon, token.Name, token.LBracket,
		token.Name, token.RBracket, token.RParen, token.RArrow, token.Name,
		token.Colon, token.Newline,
		token.Indent, token.KwReturn, token.Name, token.LBracket, token.Number,
		token.RBracket, token.Newline, token.Dedent, token.EndMarker)
}

func TestNonASCIIIdentifiers(t *testing.T) {
	toks := lex(t, "変数 = 1\n")
	if toks[0].Kind != token.Name || toks[0].Lit != "変数" {
		t.Fatalf("got %v", toks[0])
	}
	// Columns are UTF-8 byte offsets: 変数 is 6 bytes, so '=' is at col 7.
	if toks[1].Span.Start.Col != 7 {
		t.Errorf("'=' col = %d, want 7", toks[1].Span.Start.Col)
	}
}

func TestPositions(t *testing.T) {
	toks := lex(t, "x = 1\ny = 2\n")
	// y
	y := toks[4]
	if y.Lit != "y" || y.Span.Start.Line != 2 || y.Span.Start.Col != 0 {
		t.Errorf("y = %+v", y)
	}
	// 2
	two := toks[6]
	if two.Lit != "2" || two.Span.Start.Line != 2 || two.Span.Start.Col != 4 {
		t.Errorf("2 = %+v", two)
	}
	if two.Span.End.Col != 5 {
		t.Errorf("2 end col = %d, want 5", two.Span.End.Col)
	}
}

func TestCRLFLineEndings(t *testing.T) {
	assertKinds(t, "x = 1\r\ny = 2\r\n",
		token.Name, token.Eq, token.Number, token.Newline,
		token.Name, token.Eq, token.Number, token.Newline,
		token.EndMarker)
	toks := lex(t, "x = 1\r\ny = 2\r\n")
	if toks[4].Span.Start.Line != 2 {
		t.Errorf("y line = %d, want 2", toks[4].Span.Start.Line)
	}
}

func TestNoTrailingNewline(t *testing.T) {
	// A NEWLINE is synthesized before ENDMARKER.
	assertKinds(t, "x = 1",
		token.Name, token.Eq, token.Number, token.Newline, token.EndMarker)
}

func TestBracketErrors(t *testing.T) {
	assertLexError(t, "x = (1\n", "never closed")
	assertLexError(t, "x = 1)\n", "unmatched ')'")
	assertLexError(t, "x = (1]\n", "does not match")
}

func TestInvalidCharacters(t *testing.T) {
	assertLexError(t, "x = 1 ! 2\n", "'!'")
	assertLexError(t, "x = $\n", "invalid character")
	assertLexError(t, "x = ?\n", "invalid character")
}

func TestEncodingCookie(t *testing.T) {
	if _, err := New([]byte("# -*- coding: utf-8 -*-\nx = 1\n")); err != nil {
		t.Errorf("utf-8 cookie rejected: %v", err)
	}
	if _, err := New([]byte("#!/usr/bin/env python\n# coding: latin-1\nx = 1\n")); err == nil {
		t.Error("latin-1 cookie accepted")
	}
	// Cookie on line 3 is not a cookie.
	if _, err := New([]byte("x = 1\ny = 2\n# coding: latin-1\n")); err != nil {
		t.Errorf("line-3 cookie should be ignored: %v", err)
	}
	// A cookie on line 2 is ignored when line 1 contains code.
	if _, err := New([]byte("x = 1\n# coding: latin-1\n")); err != nil {
		t.Errorf("line-2 cookie after code should be ignored: %v", err)
	}
}

func TestInvalidUTF8(t *testing.T) {
	for _, src := range [][]byte{
		[]byte("x = '\xff'\n"),
		[]byte("# \xff\n"),
	} {
		if _, err := New(src); err == nil || !strings.Contains(err.Error(), "invalid UTF-8") {
			t.Errorf("New(%q) error = %v, want invalid UTF-8 error", src, err)
		}
	}
}

func TestBOM(t *testing.T) {
	toks := lex(t, "\xEF\xBB\xBFx = 1\n")
	if toks[0].Kind != token.Name || toks[0].Lit != "x" {
		t.Errorf("got %v", toks[0])
	}
	// Col is 0 as in CPython (the BOM is not part of the line), but Offset
	// still refers to the original bytes.
	if toks[0].Span.Start.Col != 0 || toks[0].Span.Start.Offset != 3 {
		t.Errorf("x pos = %+v, want col 0 / offset 3", toks[0].Span.Start)
	}
}

func TestDecoratorsAndAsync(t *testing.T) {
	assertKinds(t, "@deco\nasync def f():\n    await g()\n",
		token.At, token.Name, token.Newline,
		token.KwAsync, token.KwDef, token.Name, token.LParen, token.RParen,
		token.Colon, token.Newline,
		token.Indent, token.KwAwait, token.Name, token.LParen, token.RParen,
		token.Newline, token.Dedent, token.EndMarker)
}

func TestStringPrefixIsName(t *testing.T) {
	// An identifier that looks like a prefix but has no quote is a NAME.
	assertKinds(t, "rb = 1\n",
		token.Name, token.Eq, token.Number, token.Newline, token.EndMarker)
	// A long identifier followed by a string is NAME + STRING.
	assertKinds(t, "foo'bar'\n",
		token.Name, token.String, token.Newline, token.EndMarker)
}

func TestFStringBackslashNewline(t *testing.T) {
	// A backslash-escaped newline continues a single-quoted f-string; the
	// middle token spans the lines (matches CPython tokenize).
	toks := lex(t, "f\"a\\\nb{x}\"\n")
	assertKinds(t, "f\"a\\\nb{x}\"\n",
		token.FStringStart, token.FStringMiddle, token.LBrace, token.Name,
		token.RBrace, token.FStringEnd, token.Newline, token.EndMarker)
	mid := toks[1]
	if mid.Lit != "a\\\nb" {
		t.Errorf("middle lit = %q, want %q", mid.Lit, "a\\\nb")
	}
	if mid.Span.Start.Line != 1 || mid.Span.End.Line != 2 {
		t.Errorf("middle span = %v, want lines 1-2", mid.Span)
	}
}
