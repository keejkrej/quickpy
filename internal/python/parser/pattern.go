package parser

// Match-statement pattern parsing, following the pattern rules of CPython's
// Grammar/python.gram. Pattern spans use the same production-start/prevEnd
// mechanism as expressions: sequence, or, and class patterns absorb their
// leading delimiter, while a group pattern `(p)` stays transparent.

import (
	"github.com/keejkrej/quickpy/internal/python/ast"
	"github.com/keejkrej/quickpy/internal/python/token"
)

// canStartPattern reports whether k can begin a match pattern (used to
// detect trailing commas in sequence patterns).
func canStartPattern(k token.Kind) bool {
	switch k {
	case token.Name, token.Number, token.String, token.FStringStart,
		token.Minus, token.LParen, token.LBracket, token.LBrace,
		token.KwNone, token.KwTrue, token.KwFalse, token.Star:
		return true
	}
	return false
}

// parseOpenPatterns parses the patterns of a case clause: a top-level comma
// creates an unparenthesized MatchSequence.
func (p *parser) parseOpenPatterns() (ast.Pattern, error) {
	start := p.tok().Span.Start
	first, err := p.parseMaybeStarPattern()
	if err != nil {
		return nil, err
	}
	if !p.at(token.Comma) {
		if _, ok := first.(*ast.MatchStar); ok {
			return nil, p.unexpected() // a lone star pattern needs a comma
		}
		return first, nil
	}
	patterns := []ast.Pattern{first}
	for p.accept(token.Comma) {
		if !canStartPattern(p.kind()) {
			break // trailing comma
		}
		pat, err := p.parseMaybeStarPattern()
		if err != nil {
			return nil, err
		}
		patterns = append(patterns, pat)
	}
	return &ast.MatchSequence{Base: p.base(start), Patterns: patterns}, nil
}

// maybe_star_pattern: star_pattern | pattern
func (p *parser) parseMaybeStarPattern() (ast.Pattern, error) {
	if p.at(token.Star) {
		start := p.next().Span.Start
		t, err := p.expect(token.Name)
		if err != nil {
			return nil, err
		}
		name := t.Lit
		if name == "_" {
			name = ""
		}
		return &ast.MatchStar{Base: p.base(start), Name: name}, nil
	}
	return p.parsePattern()
}

// pattern: as_pattern | or_pattern
func (p *parser) parsePattern() (ast.Pattern, error) {
	start := p.tok().Span.Start
	pat, err := p.parseOrPattern()
	if err != nil {
		return nil, err
	}
	if p.accept(token.KwAs) {
		t, err := p.expect(token.Name)
		if err != nil {
			return nil, err
		}
		if t.Lit == "_" {
			return nil, p.errorf(t.Span.Start, "cannot use '_' as a target")
		}
		pat = &ast.MatchAs{Base: p.base(start), Pattern: pat, Name: t.Lit}
	}
	return pat, nil
}

// or_pattern: '|'.closed_pattern+
func (p *parser) parseOrPattern() (ast.Pattern, error) {
	start := p.tok().Span.Start
	first, err := p.parseClosedPattern()
	if err != nil {
		return nil, err
	}
	if !p.at(token.VBar) {
		return first, nil
	}
	patterns := []ast.Pattern{first}
	for p.accept(token.VBar) {
		pat, err := p.parseClosedPattern()
		if err != nil {
			return nil, err
		}
		patterns = append(patterns, pat)
	}
	return &ast.MatchOr{Base: p.base(start), Patterns: patterns}, nil
}

func (p *parser) parseClosedPattern() (ast.Pattern, error) {
	t := p.tok()
	switch t.Kind {
	case token.Name:
		// Wildcard takes precedence over value/class patterns, like the
		// grammar's ordered choice.
		if t.Lit == "_" {
			p.next()
			return &ast.MatchAs{Base: ast.Base{Span: t.Span}}, nil
		}
		if p.peekKind(1) == token.Dot {
			start := t.Span.Start
			expr, err := p.parsePatternAttr()
			if err != nil {
				return nil, err
			}
			if p.at(token.LParen) {
				return p.parseClassPattern(expr, start)
			}
			return &ast.MatchValue{Base: ast.Base{Span: token.Span{Start: expr.Pos(), End: expr.End()}}, Value: expr}, nil
		}
		if p.peekKind(1) == token.LParen {
			p.next()
			cls := &ast.Name{Base: ast.Base{Span: t.Span}, Id: t.Lit, Ctx: ast.Load}
			return p.parseClassPattern(cls, t.Span.Start)
		}
		p.next() // capture pattern
		return &ast.MatchAs{Base: ast.Base{Span: t.Span}, Name: t.Lit}, nil
	case token.Number, token.Minus:
		e, err := p.parsePatternNumber()
		if err != nil {
			return nil, err
		}
		return &ast.MatchValue{Base: ast.Base{Span: token.Span{Start: e.Pos(), End: e.End()}}, Value: e}, nil
	case token.String, token.FStringStart:
		e, err := p.parsePatternString()
		if err != nil {
			return nil, err
		}
		return &ast.MatchValue{Base: ast.Base{Span: token.Span{Start: e.Pos(), End: e.End()}}, Value: e}, nil
	case token.KwNone:
		p.next()
		return &ast.MatchSingleton{Base: ast.Base{Span: t.Span}, Value: nil}, nil
	case token.KwTrue:
		p.next()
		return &ast.MatchSingleton{Base: ast.Base{Span: t.Span}, Value: true}, nil
	case token.KwFalse:
		p.next()
		return &ast.MatchSingleton{Base: ast.Base{Span: t.Span}, Value: false}, nil
	case token.LParen:
		return p.parseGroupOrSequencePattern()
	case token.LBracket:
		return p.parseBracketSequencePattern()
	case token.LBrace:
		return p.parseMappingPattern()
	}
	return nil, p.unexpected()
}

// parsePatternAttr parses the dotted name of a value or class pattern:
// NAME ('.' NAME)+. The caller has verified the leading NAME '.'.
func (p *parser) parsePatternAttr() (ast.Expr, error) {
	t := p.next() // NAME
	start := t.Span.Start
	var node ast.Expr = &ast.Name{Base: ast.Base{Span: t.Span}, Id: t.Lit, Ctx: ast.Load}
	for p.accept(token.Dot) {
		nt, err := p.expect(token.Name)
		if err != nil {
			return nil, err
		}
		node = &ast.Attribute{Base: p.base(start), Value: node, Attr: nt.Lit, Ctx: ast.Load}
	}
	return node, nil
}

// parsePatternNumber parses a literal-pattern number: a possibly signed real
// or imaginary number, or a complex literal `real ± imaginary`.
func (p *parser) parsePatternNumber() (ast.Expr, error) {
	start := p.tok().Span.Start
	left, err := p.parseSignedNumber()
	if err != nil {
		return nil, err
	}
	var op ast.Operator
	switch p.kind() {
	case token.Plus:
		op = ast.Add
	case token.Minus:
		op = ast.Sub
	default:
		return left, nil
	}
	if isImaginary(left) {
		return nil, p.errorf(left.Pos(), "real number required in complex literal")
	}
	p.next() // '+' / '-'
	rt, err := p.expect(token.Number)
	if err != nil {
		return nil, err
	}
	right, err := p.constantFromNumber(rt)
	if err != nil {
		return nil, err
	}
	if !isImaginary(right) {
		return nil, p.errorf(rt.Span.Start, "imaginary number required in complex literal")
	}
	return &ast.BinOp{Base: p.base(start), Left: left, Op: op, Right: right}, nil
}

func (p *parser) parseSignedNumber() (ast.Expr, error) {
	if p.at(token.Minus) {
		start := p.next().Span.Start
		t, err := p.expect(token.Number)
		if err != nil {
			return nil, err
		}
		c, err := p.constantFromNumber(t)
		if err != nil {
			return nil, err
		}
		return &ast.UnaryOp{Base: p.base(start), Op: ast.USub, Operand: c}, nil
	}
	t, err := p.expect(token.Number)
	if err != nil {
		return nil, err
	}
	return p.constantFromNumber(t)
}

// isImaginary reports whether e is an imaginary-number constant (possibly
// under a unary minus).
func isImaginary(e ast.Expr) bool {
	if u, ok := e.(*ast.UnaryOp); ok {
		e = u.Operand
	}
	c, ok := e.(*ast.Constant)
	if !ok {
		return false
	}
	_, ok = c.Value.(complex128)
	return ok
}

// parsePatternString parses a string literal pattern, including implicit
// concatenation and f-strings. CPython's AST parser accepts JoinedStr here;
// later compilation stages reject dynamic value patterns.
func (p *parser) parsePatternString() (ast.Expr, error) {
	return p.parseStrings()
}

// parseGroupOrSequencePattern parses '(' ... ')': the empty sequence, a
// transparent group `(p)`, or a sequence `(p, ...)`.
func (p *parser) parseGroupOrSequencePattern() (ast.Pattern, error) {
	start := p.next().Span.Start // '('
	if p.at(token.RParen) {
		p.next()
		return &ast.MatchSequence{Base: p.base(start)}, nil
	}
	first, err := p.parseMaybeStarPattern()
	if err != nil {
		return nil, err
	}
	if !p.at(token.Comma) {
		if _, ok := first.(*ast.MatchStar); ok {
			return nil, p.unexpected() // '(*p)' is not a valid group
		}
		if _, err := p.expect(token.RParen); err != nil {
			return nil, err
		}
		return first, nil // group: the inner pattern keeps its own span
	}
	patterns := []ast.Pattern{first}
	for p.accept(token.Comma) {
		if p.at(token.RParen) {
			break
		}
		pat, err := p.parseMaybeStarPattern()
		if err != nil {
			return nil, err
		}
		patterns = append(patterns, pat)
	}
	if _, err := p.expect(token.RParen); err != nil {
		return nil, err
	}
	return &ast.MatchSequence{Base: p.base(start), Patterns: patterns}, nil
}

func (p *parser) parseBracketSequencePattern() (ast.Pattern, error) {
	start := p.next().Span.Start // '['
	var patterns []ast.Pattern
	for !p.at(token.RBracket) {
		pat, err := p.parseMaybeStarPattern()
		if err != nil {
			return nil, err
		}
		patterns = append(patterns, pat)
		if !p.accept(token.Comma) {
			break
		}
	}
	if _, err := p.expect(token.RBracket); err != nil {
		return nil, err
	}
	return &ast.MatchSequence{Base: p.base(start), Patterns: patterns}, nil
}

func (p *parser) parseMappingPattern() (ast.Pattern, error) {
	start := p.next().Span.Start // '{'
	var keys []ast.Expr
	var patterns []ast.Pattern
	rest := ""
	for !p.at(token.RBrace) {
		if p.accept(token.DoubleStar) {
			t, err := p.expect(token.Name)
			if err != nil {
				return nil, err
			}
			if t.Lit == "_" {
				return nil, p.errorf(t.Span.Start, "cannot use '_' as a target")
			}
			rest = t.Lit
			p.accept(token.Comma)
			break // '**rest' must be the last item
		}
		key, err := p.parseMappingKey()
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(token.Colon); err != nil {
			return nil, err
		}
		pat, err := p.parsePattern()
		if err != nil {
			return nil, err
		}
		keys = append(keys, key)
		patterns = append(patterns, pat)
		if !p.accept(token.Comma) {
			break
		}
	}
	if _, err := p.expect(token.RBrace); err != nil {
		return nil, err
	}
	return &ast.MatchMapping{Base: p.base(start), Keys: keys, Patterns: patterns, Rest: rest}, nil
}

// parseMappingKey parses a mapping-pattern key: a literal expression or a
// dotted name.
func (p *parser) parseMappingKey() (ast.Expr, error) {
	t := p.tok()
	switch t.Kind {
	case token.Number, token.Minus:
		return p.parsePatternNumber()
	case token.String, token.FStringStart:
		return p.parsePatternString()
	case token.KwNone:
		p.next()
		return &ast.Constant{Base: ast.Base{Span: t.Span}, Value: nil, Raw: t.Lit}, nil
	case token.KwTrue:
		p.next()
		return &ast.Constant{Base: ast.Base{Span: t.Span}, Value: true, Raw: t.Lit}, nil
	case token.KwFalse:
		p.next()
		return &ast.Constant{Base: ast.Base{Span: t.Span}, Value: false, Raw: t.Lit}, nil
	case token.Name:
		if p.peekKind(1) == token.Dot {
			return p.parsePatternAttr()
		}
	}
	return nil, p.errorf(t.Span.Start, "mapping pattern keys may only match literals and attribute lookups")
}

// parseClassPattern parses `cls '(' [patterns] [keyword patterns] ')'`.
// start is the beginning of cls; the current token is '('.
func (p *parser) parseClassPattern(cls ast.Expr, start token.Position) (ast.Pattern, error) {
	p.next() // '('
	var patterns []ast.Pattern
	var kwdAttrs []string
	var kwdPatterns []ast.Pattern
	for !p.at(token.RParen) {
		if p.at(token.Name) && p.peekKind(1) == token.Eq {
			nameTok := p.next()
			p.next() // '='
			pat, err := p.parsePattern()
			if err != nil {
				return nil, err
			}
			kwdAttrs = append(kwdAttrs, nameTok.Lit)
			kwdPatterns = append(kwdPatterns, pat)
		} else {
			if len(kwdAttrs) > 0 {
				return nil, p.errorf(p.tok().Span.Start, "positional patterns follow keyword patterns")
			}
			pat, err := p.parsePattern()
			if err != nil {
				return nil, err
			}
			patterns = append(patterns, pat)
		}
		if !p.accept(token.Comma) {
			break
		}
	}
	if _, err := p.expect(token.RParen); err != nil {
		return nil, err
	}
	return &ast.MatchClass{
		Base: p.base(start), Cls: cls,
		Patterns: patterns, KwdAttrs: kwdAttrs, KwdPatterns: kwdPatterns,
	}, nil
}
