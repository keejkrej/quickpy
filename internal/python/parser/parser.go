// Package parser implements a recursive-descent parser for Python source
// code, producing the CPython-compatible AST defined in python/ast.
//
// Parsing follows CPython's Grammar/python.gram: precedence and
// associativity match the PEG grammar (power is right-associative, comparison
// chains collapse into a single Compare node, lambda and conditional
// expressions bind loosest). Node spans reproduce CPython's ast positions
// exactly, including the way enclosing productions absorb parentheses:
// in `(a) + b` the BinOp starts at the `(` while the Name keeps its own span.
//
// Parse parses a whole module (ast.parse mode="exec"); ParseExpr parses a
// single expression (mode="eval"). The soft keywords match/case/type and the
// parenthesized with-items form are disambiguated by bounded backtracking,
// mirroring the PEG grammar's ordered choice.
package parser

import (
	"fmt"

	"golang.org/x/text/unicode/norm"

	"github.com/keejkrej/quickpy/internal/python/ast"
	"github.com/keejkrej/quickpy/internal/python/lexer"
	"github.com/keejkrej/quickpy/internal/python/token"
)

// Error is a syntax error at a specific source position.
type Error struct {
	Pos token.Position
	Msg string
}

func (e *Error) Error() string { return fmt.Sprintf("%s: %s", e.Pos, e.Msg) }

type parser struct {
	src      []byte
	toks     []token.Token
	comments []lexer.Comment // side-channel comments, in source order
	i        int             // index of the current (not yet consumed) token
	prevEnd  token.Position  // end of the most recently consumed token
	lastEnd  token.Position  // end of the most recent non-whitespace token
	depth    int             // active recursive productions without delimiters
}

const (
	maxNesting     = 200
	maxLineTokens  = 16384
	maxNumberBytes = 4300
	tooComplex     = "expression or block too complex"
)

// newParser enforces QuickPy's structural limits as it builds the token
// stream, before recursive descent or arbitrary-precision number conversion.
func newParser(src []byte) (*parser, error) {
	l, err := lexer.New(src)
	if err != nil {
		return nil, lexError(err)
	}
	p := &parser{src: src}
	depth, width := 0, 0
	for {
		t, err := l.Next()
		if err != nil {
			return nil, lexError(err)
		}
		width++
		switch t.Kind {
		case token.Newline:
			width = 0 // only logical newlines end a statement
		case token.LParen, token.LBracket, token.LBrace, token.Indent:
			depth++
		case token.RParen, token.RBracket, token.RBrace, token.Dedent:
			depth--
		case token.Number:
			if len(t.Lit) > maxNumberBytes {
				return nil, &Error{Pos: t.Span.Start, Msg: "numeric literal too long"}
			}
		case token.Name:
			// The lexer preserves raw text. CPython normalizes identifiers
			// when interning them in the parser.
			if !isASCII(t.Lit) {
				t.Lit = norm.NFKC.String(t.Lit)
			}
		}
		if depth > maxNesting || width > maxLineTokens {
			return nil, &Error{Pos: t.Span.Start, Msg: tooComplex}
		}
		p.toks = append(p.toks, t)
		if t.Kind == token.EndMarker {
			p.comments = l.Comments()
			return p, nil
		}
	}
}

func lexError(err error) error {
	if le, ok := err.(*lexer.Error); ok {
		return &Error{Pos: le.Pos, Msg: le.Msg}
	}
	return err
}

// Some grammar rules can recurse without opening a bracket or indent.
// Count these edges together, even across groups and logical lines (elif).
func (p *parser) enterRecursion() error {
	if p.depth >= maxNesting {
		return &Error{Pos: p.tok().Span.Start, Msg: tooComplex}
	}
	p.depth++
	return nil
}

func (p *parser) leaveRecursion() { p.depth-- }

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// Parse parses src as a module, mirroring CPython's ast.parse(src,
// mode="exec").
func Parse(src []byte) (*ast.Module, error) {
	p, err := newParser(src)
	if err != nil {
		return nil, err
	}
	if p.at(token.Indent) {
		return nil, p.errorf(p.tok().Span.Start, "unexpected indent")
	}
	var body []ast.Stmt
	for !p.at(token.EndMarker) {
		if p.accept(token.Newline) {
			continue
		}
		stmts, err := p.parseStatement()
		if err != nil {
			return nil, err
		}
		body = append(body, stmts...)
	}
	span := token.Span{Start: token.Position{Line: 1}, End: p.tok().Span.Start}
	return &ast.Module{Base: ast.Base{Span: span}, Body: body}, nil
}

// ParseExpr parses src as a single expression, mirroring CPython's
// ast.parse(src, mode="eval"): the source must hold exactly one expression
// (possibly an unparenthesized tuple), surrounded only by whitespace,
// comments, and newlines.
func ParseExpr(src []byte) (ast.Expr, error) {
	p, err := newParser(src)
	if err != nil {
		return nil, err
	}
	if p.at(token.Indent) {
		return nil, p.errorf(p.tok().Span.Start, "unexpected indent")
	}
	e, err := p.parseExpressions()
	if err != nil {
		return nil, err
	}
	for p.at(token.Newline) {
		p.next()
	}
	if !p.at(token.EndMarker) {
		return nil, p.unexpected()
	}
	return e, nil
}

// --- token cursor ---

func (p *parser) tok() token.Token { return p.toks[p.i] }

func (p *parser) kind() token.Kind { return p.toks[p.i].Kind }

func (p *parser) peekKind(n int) token.Kind {
	if p.i+n >= len(p.toks) {
		return token.EndMarker
	}
	return p.toks[p.i+n].Kind
}

func (p *parser) next() token.Token {
	t := p.toks[p.i]
	p.prevEnd = t.Span.End
	switch t.Kind {
	case token.Newline, token.Indent, token.Dedent, token.EndMarker:
		// Whitespace tokens never end a statement span: a compound statement
		// ends at its last non-whitespace token (CPython behaves the same
		// way, which is how a trailing ';' ends up inside `if x: pass;`).
	default:
		p.lastEnd = t.Span.End
	}
	if p.i < len(p.toks)-1 {
		p.i++
	}
	return t
}

func (p *parser) at(k token.Kind) bool { return p.kind() == k }

// parserState is a saved cursor for bounded backtracking (soft-keyword and
// parenthesized with-items disambiguation).
type parserState struct {
	i       int
	prevEnd token.Position
	lastEnd token.Position
}

func (p *parser) save() parserState { return parserState{p.i, p.prevEnd, p.lastEnd} }

func (p *parser) restore(s parserState) { p.i, p.prevEnd, p.lastEnd = s.i, s.prevEnd, s.lastEnd }

func (p *parser) accept(k token.Kind) bool {
	if p.at(k) {
		p.next()
		return true
	}
	return false
}

func (p *parser) expect(k token.Kind) (token.Token, error) {
	if !p.at(k) {
		return token.Token{}, p.errorf(p.tok().Span.Start, "expected %q", k.String())
	}
	return p.next(), nil
}

func (p *parser) errorf(pos token.Position, format string, args ...any) error {
	return &Error{Pos: pos, Msg: fmt.Sprintf(format, args...)}
}

// unexpected reports a generic syntax error at the current token.
func (p *parser) unexpected() error {
	if p.at(token.EndMarker) {
		return p.errorf(p.tok().Span.Start, "unexpected end of input")
	}
	return p.errorf(p.tok().Span.Start, "invalid syntax")
}

// spanFrom is the span of a production that began at start: it ends after
// the most recently consumed token, so a trailing `)` consumed by the
// production extends the span even when the returned child node keeps a
// tighter one (CPython behaves the same way).
func (p *parser) spanFrom(start token.Position) token.Span {
	return token.Span{Start: start, End: p.prevEnd}
}

func (p *parser) base(start token.Position) ast.Base {
	return ast.Base{Span: p.spanFrom(start)}
}

// canStartExpression reports whether k can begin an expression (used to
// detect trailing commas in element lists).
func canStartExpression(k token.Kind) bool {
	switch k {
	case token.Name, token.Number, token.String, token.FStringStart, token.TStringStart,
		token.LParen, token.LBracket, token.LBrace,
		token.Plus, token.Minus, token.Tilde, token.Ellipsis,
		token.KwTrue, token.KwFalse, token.KwNone,
		token.KwNot, token.KwLambda, token.KwAwait:
		return true
	}
	return false
}
