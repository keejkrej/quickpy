package parser

import (
	"github.com/keejkrej/quickpy/internal/python/ast"
	"github.com/keejkrej/quickpy/internal/python/token"
)

// parseExpressions parses the eval-mode top level: `expression (','
// expression)* [',']`. Note that starred elements are not allowed here
// (CPython's `expressions` rule, not `star_expressions`).
func (p *parser) parseExpressions() (ast.Expr, error) {
	start := p.tok().Span.Start
	first, err := p.parseExpression()
	if err != nil {
		return nil, err
	}
	if !p.at(token.Comma) {
		return first, nil
	}
	elts := []ast.Expr{first}
	for p.accept(token.Comma) {
		if !canStartExpression(p.kind()) {
			break // trailing comma
		}
		e, err := p.parseExpression()
		if err != nil {
			return nil, err
		}
		elts = append(elts, e)
	}
	return &ast.Tuple{Base: p.base(start), Elts: elts, Ctx: ast.Load}, nil
}

// parseStarExpressions parses `star_expression (',' star_expression)*
// [',']` (used for yield values and f-string replacement fields).
func (p *parser) parseStarExpressions() (ast.Expr, error) {
	start := p.tok().Span.Start
	first, err := p.parseStarExpression()
	if err != nil {
		return nil, err
	}
	if !p.at(token.Comma) {
		return first, nil
	}
	elts := []ast.Expr{first}
	for p.accept(token.Comma) {
		if !canStartExpression(p.kind()) && !p.at(token.Star) {
			break
		}
		e, err := p.parseStarExpression()
		if err != nil {
			return nil, err
		}
		elts = append(elts, e)
	}
	return &ast.Tuple{Base: p.base(start), Elts: elts, Ctx: ast.Load}, nil
}

// star_expression: '*' bitwise_or | expression
func (p *parser) parseStarExpression() (ast.Expr, error) {
	if p.at(token.Star) {
		start := p.next().Span.Start
		v, err := p.parseBinary(1)
		if err != nil {
			return nil, err
		}
		return &ast.Starred{Base: p.base(start), Value: v, Ctx: ast.Load}, nil
	}
	return p.parseExpression()
}

// star_named_expression: '*' bitwise_or | named_expression
func (p *parser) parseStarNamedExpression() (ast.Expr, error) {
	if p.at(token.Star) {
		start := p.next().Span.Start
		v, err := p.parseBinary(1)
		if err != nil {
			return nil, err
		}
		return &ast.Starred{Base: p.base(start), Value: v, Ctx: ast.Load}, nil
	}
	return p.parseNamedExpression()
}

// named_expression: NAME ':=' expression | expression !':='
func (p *parser) parseNamedExpression() (ast.Expr, error) {
	if p.at(token.Name) && p.peekKind(1) == token.ColonEq {
		start := p.tok().Span.Start
		nameTok := p.next()
		target := &ast.Name{Base: ast.Base{Span: nameTok.Span}, Id: nameTok.Lit, Ctx: ast.Store}
		p.next() // ':='
		v, err := p.parseExpression()
		if err != nil {
			return nil, err
		}
		return &ast.NamedExpr{Base: p.base(start), Target: target, Value: v}, nil
	}
	e, err := p.parseExpression()
	if err != nil {
		return nil, err
	}
	if p.at(token.ColonEq) {
		return nil, p.errorf(e.Pos(), "cannot use assignment expressions with %s", describeExpr(e))
	}
	return e, nil
}

// expression: lambdef | disjunction ['if' disjunction 'else' expression]
func (p *parser) parseExpression() (ast.Expr, error) {
	if p.at(token.KwLambda) {
		return p.parseLambda()
	}
	start := p.tok().Span.Start
	body, err := p.parseDisjunction()
	if err != nil {
		return nil, err
	}
	if !p.at(token.KwIf) {
		return body, nil
	}
	if err := p.enterRecursion(); err != nil {
		return nil, err
	}
	defer p.leaveRecursion()
	p.next()
	test, err := p.parseDisjunction()
	if err != nil {
		return nil, err
	}
	if !p.accept(token.KwElse) {
		return nil, p.errorf(p.tok().Span.Start, "expected 'else' after 'if' expression")
	}
	orElse, err := p.parseExpression()
	if err != nil {
		return nil, err
	}
	return &ast.IfExp{Base: p.base(start), Test: test, Body: body, OrElse: orElse}, nil
}

func (p *parser) parseDisjunction() (ast.Expr, error) {
	start := p.tok().Span.Start
	first, err := p.parseConjunction()
	if err != nil {
		return nil, err
	}
	if !p.at(token.KwOr) {
		return first, nil
	}
	values := []ast.Expr{first}
	for p.accept(token.KwOr) {
		v, err := p.parseConjunction()
		if err != nil {
			return nil, err
		}
		values = append(values, v)
	}
	return &ast.BoolOp{Base: p.base(start), Op: ast.Or, Values: values}, nil
}

func (p *parser) parseConjunction() (ast.Expr, error) {
	start := p.tok().Span.Start
	first, err := p.parseInversion()
	if err != nil {
		return nil, err
	}
	if !p.at(token.KwAnd) {
		return first, nil
	}
	values := []ast.Expr{first}
	for p.accept(token.KwAnd) {
		v, err := p.parseInversion()
		if err != nil {
			return nil, err
		}
		values = append(values, v)
	}
	return &ast.BoolOp{Base: p.base(start), Op: ast.And, Values: values}, nil
}

// inversion: 'not' inversion | comparison
func (p *parser) parseInversion() (ast.Expr, error) {
	if p.at(token.KwNot) {
		if err := p.enterRecursion(); err != nil {
			return nil, err
		}
		defer p.leaveRecursion()
		start := p.next().Span.Start
		operand, err := p.parseInversion()
		if err != nil {
			return nil, err
		}
		return &ast.UnaryOp{Base: p.base(start), Op: ast.Not, Operand: operand}, nil
	}
	return p.parseComparison()
}

// comparison: bitwise_or compare_op_bitwise_or_pair*; a chain collapses into
// a single Compare node.
func (p *parser) parseComparison() (ast.Expr, error) {
	start := p.tok().Span.Start
	left, err := p.parseBinary(1)
	if err != nil {
		return nil, err
	}
	var ops []ast.CmpOp
	var comparators []ast.Expr
	for {
		var op ast.CmpOp
		switch p.kind() {
		case token.EqEq:
			op = ast.Eq
		case token.NotEq:
			op = ast.NotEq
		case token.Lt:
			op = ast.Lt
		case token.LtEq:
			op = ast.LtE
		case token.Gt:
			op = ast.Gt
		case token.GtEq:
			op = ast.GtE
		case token.KwIn:
			op = ast.In
		case token.KwNot:
			p.next()
			if !p.at(token.KwIn) {
				return nil, p.unexpected()
			}
			op = ast.NotIn
		case token.KwIs:
			p.next()
			if p.at(token.KwNot) {
				op = ast.IsNot
			} else {
				// 'is' consumed; the operand follows directly.
				right, err := p.parseBinary(1)
				if err != nil {
					return nil, err
				}
				ops = append(ops, ast.Is)
				comparators = append(comparators, right)
				continue
			}
		default:
			if len(ops) == 0 {
				return left, nil
			}
			return &ast.Compare{Base: p.base(start), Left: left, Ops: ops, Comparators: comparators}, nil
		}
		p.next()
		right, err := p.parseBinary(1)
		if err != nil {
			return nil, err
		}
		ops = append(ops, op)
		comparators = append(comparators, right)
	}
}

// binPrec maps binary operator tokens of the arithmetic/bitwise tower to
// their precedence (all left-associative). Comparison, boolean, and power
// operators are handled by dedicated functions.
var binPrec = map[token.Kind]struct {
	prec int
	op   ast.Operator
}{
	token.VBar:        {1, ast.BitOr},
	token.Caret:       {2, ast.BitXor},
	token.Amper:       {3, ast.BitAnd},
	token.LShift:      {4, ast.LShift},
	token.RShift:      {4, ast.RShift},
	token.Plus:        {5, ast.Add},
	token.Minus:       {5, ast.Sub},
	token.Star:        {6, ast.Mult},
	token.Slash:       {6, ast.Div},
	token.DoubleSlash: {6, ast.FloorDiv},
	token.Percent:     {6, ast.Mod},
	token.At:          {6, ast.MatMult},
}

// parseBinary is the precedence-climbing loop for bitwise_or through term.
// parseBinary(1) parses a full bitwise_or.
func (p *parser) parseBinary(minPrec int) (ast.Expr, error) {
	start := p.tok().Span.Start
	left, err := p.parseFactor()
	if err != nil {
		return nil, err
	}
	for {
		info, ok := binPrec[p.kind()]
		if !ok || info.prec < minPrec {
			return left, nil
		}
		p.next()
		right, err := p.parseBinary(info.prec + 1)
		if err != nil {
			return nil, err
		}
		left = &ast.BinOp{Base: p.base(start), Left: left, Op: info.op, Right: right}
	}
}

// factor: ('+' | '-' | '~') factor | power
func (p *parser) parseFactor() (ast.Expr, error) {
	var op ast.UnaryOperator
	switch p.kind() {
	case token.Plus:
		op = ast.UAdd
	case token.Minus:
		op = ast.USub
	case token.Tilde:
		op = ast.Invert
	default:
		return p.parsePower()
	}
	if err := p.enterRecursion(); err != nil {
		return nil, err
	}
	defer p.leaveRecursion()
	start := p.next().Span.Start
	operand, err := p.parseFactor()
	if err != nil {
		return nil, err
	}
	return &ast.UnaryOp{Base: p.base(start), Op: op, Operand: operand}, nil
}

// power: await_primary ['**' factor] (right-associative through factor)
func (p *parser) parsePower() (ast.Expr, error) {
	start := p.tok().Span.Start
	left, err := p.parseAwaitPrimary()
	if err != nil {
		return nil, err
	}
	if !p.at(token.DoubleStar) {
		return left, nil
	}
	if err := p.enterRecursion(); err != nil {
		return nil, err
	}
	defer p.leaveRecursion()
	p.next()
	right, err := p.parseFactor()
	if err != nil {
		return nil, err
	}
	return &ast.BinOp{Base: p.base(start), Left: left, Op: ast.Pow, Right: right}, nil
}

// await_primary: 'await' primary | primary
func (p *parser) parseAwaitPrimary() (ast.Expr, error) {
	if p.at(token.KwAwait) {
		start := p.next().Span.Start
		v, err := p.parsePrimary()
		if err != nil {
			return nil, err
		}
		return &ast.Await{Base: p.base(start), Value: v}, nil
	}
	return p.parsePrimary()
}

// primary: atom followed by attribute / call / subscript trailers.
func (p *parser) parsePrimary() (ast.Expr, error) {
	start := p.tok().Span.Start
	node, err := p.parseAtom()
	if err != nil {
		return nil, err
	}
	return p.parseTrailers(node, start)
}

// parseTrailers applies `.NAME`, `(...)`, and `[...]` postfix operations.
// start is the syntactic start of the enclosing primary (which may be a
// parenthesis absorbed by an inner group).
func (p *parser) parseTrailers(node ast.Expr, start token.Position) (ast.Expr, error) {
	for {
		switch p.kind() {
		case token.Dot:
			p.next()
			nameTok, err := p.expect(token.Name)
			if err != nil {
				return nil, err
			}
			node = &ast.Attribute{Base: p.base(start), Value: node, Attr: nameTok.Lit, Ctx: ast.Load}
		case token.LParen:
			lparen := p.next()
			args, keywords, err := p.parseCallArgs(lparen, true)
			if err != nil {
				return nil, err
			}
			node = &ast.Call{Base: p.base(start), Func: node, Args: args, Keywords: keywords}
		case token.LBracket:
			p.next()
			slice, err := p.parseSlices()
			if err != nil {
				return nil, err
			}
			if _, err := p.expect(token.RBracket); err != nil {
				return nil, err
			}
			node = &ast.Subscript{Base: p.base(start), Value: node, Slice: slice, Ctx: ast.Load}
		default:
			return node, nil
		}
	}
}

// parseCallArgs parses arguments after the opening parenthesis of a call,
// consuming the closing parenthesis. A generator expression as the sole
// argument (`f(x for x in y)`) reuses the call's parentheses for its span;
// allowGenexp is false for class bases, where that form is invalid.
func (p *parser) parseCallArgs(lparen token.Token, allowGenexp bool) ([]ast.Expr, []*ast.Keyword, error) {
	var args []ast.Expr
	var keywords []*ast.Keyword
	seenDoubleStar := false
	first := true
	for !p.at(token.RParen) {
		switch {
		case p.at(token.DoubleStar):
			start := p.next().Span.Start
			v, err := p.parseExpression()
			if err != nil {
				return nil, nil, err
			}
			keywords = append(keywords, &ast.Keyword{Base: p.base(start), Arg: "", Value: v})
			seenDoubleStar = true
		case p.at(token.Star):
			if seenDoubleStar {
				return nil, nil, p.errorf(p.tok().Span.Start,
					"iterable argument unpacking follows keyword argument unpacking")
			}
			start := p.next().Span.Start
			v, err := p.parseExpression()
			if err != nil {
				return nil, nil, err
			}
			args = append(args, &ast.Starred{Base: p.base(start), Value: v, Ctx: ast.Load})
		case p.at(token.Name) && p.peekKind(1) == token.Eq:
			start := p.tok().Span.Start
			nameTok := p.next()
			p.next() // '='
			v, err := p.parseExpression()
			if err != nil {
				return nil, nil, err
			}
			keywords = append(keywords, &ast.Keyword{Base: p.base(start), Arg: nameTok.Lit, Value: v})
		default:
			pos := p.tok().Span.Start
			e, err := p.parseNamedExpression()
			if err != nil {
				return nil, nil, err
			}
			if first && allowGenexp && (p.at(token.KwFor) || (p.at(token.KwAsync) && p.peekKind(1) == token.KwFor)) {
				generators, err := p.parseComprehensions()
				if err != nil {
					return nil, nil, err
				}
				if !p.at(token.RParen) {
					return nil, nil, p.errorf(pos, "Generator expression must be parenthesized")
				}
				p.next()
				genexp := &ast.GeneratorExp{
					Base:       ast.Base{Span: p.spanFrom(lparen.Span.Start)},
					Elt:        e,
					Generators: generators,
				}
				return []ast.Expr{genexp}, nil, nil
			}
			if len(keywords) > 0 {
				if seenDoubleStar {
					return nil, nil, p.errorf(pos, "positional argument follows keyword argument unpacking")
				}
				return nil, nil, p.errorf(pos, "positional argument follows keyword argument")
			}
			args = append(args, e)
		}
		first = false
		if !p.accept(token.Comma) {
			break
		}
	}
	if _, err := p.expect(token.RParen); err != nil {
		return nil, nil, err
	}
	return args, keywords, nil
}

// parseSlices parses the contents of a subscript, after '[' and up to (not
// including) ']': a single slice/expression, or a tuple of them.
func (p *parser) parseSlices() (ast.Expr, error) {
	if p.at(token.RBracket) {
		return nil, p.unexpected()
	}
	start := p.tok().Span.Start
	first, err := p.parseSliceItem()
	if err != nil {
		return nil, err
	}
	_, firstStarred := first.(*ast.Starred)
	if !p.at(token.Comma) && !firstStarred {
		return first, nil
	}
	elts := []ast.Expr{first}
	for p.accept(token.Comma) {
		if p.at(token.RBracket) {
			break
		}
		e, err := p.parseSliceItem()
		if err != nil {
			return nil, err
		}
		elts = append(elts, e)
	}
	return &ast.Tuple{Base: p.base(start), Elts: elts, Ctx: ast.Load}, nil
}

// slice: [expression] ':' [expression] [':' [expression]]
//
//	| named_expression | starred_expression
func (p *parser) parseSliceItem() (ast.Expr, error) {
	start := p.tok().Span.Start
	if p.at(token.Star) {
		p.next()
		v, err := p.parseExpression()
		if err != nil {
			return nil, err
		}
		return &ast.Starred{Base: p.base(start), Value: v, Ctx: ast.Load}, nil
	}
	var lower ast.Expr
	if !p.at(token.Colon) {
		if p.at(token.Name) && p.peekKind(1) == token.ColonEq {
			return p.parseNamedExpression()
		}
		e, err := p.parseExpression()
		if err != nil {
			return nil, err
		}
		if !p.at(token.Colon) {
			return e, nil
		}
		lower = e
	}
	p.next() // ':'
	var upper, step ast.Expr
	var err error
	if canStartExpression(p.kind()) {
		if upper, err = p.parseExpression(); err != nil {
			return nil, err
		}
	}
	if p.accept(token.Colon) {
		if canStartExpression(p.kind()) {
			if step, err = p.parseExpression(); err != nil {
				return nil, err
			}
		}
	}
	return &ast.Slice{Base: p.base(start), Lower: lower, Upper: upper, Step: step}, nil
}

// --- atoms ---

func (p *parser) parseAtom() (ast.Expr, error) {
	t := p.tok()
	switch t.Kind {
	case token.Name:
		p.next()
		return &ast.Name{Base: ast.Base{Span: t.Span}, Id: t.Lit, Ctx: ast.Load}, nil
	case token.Number:
		p.next()
		return p.constantFromNumber(t)
	case token.String, token.FStringStart:
		return p.parseStrings()
	case token.TStringStart:
		return nil, p.errorf(t.Span.Start, "t-string literals are not supported")
	case token.KwTrue:
		p.next()
		return &ast.Constant{Base: ast.Base{Span: t.Span}, Value: true, Raw: t.Lit}, nil
	case token.KwFalse:
		p.next()
		return &ast.Constant{Base: ast.Base{Span: t.Span}, Value: false, Raw: t.Lit}, nil
	case token.KwNone:
		p.next()
		return &ast.Constant{Base: ast.Base{Span: t.Span}, Value: nil, Raw: t.Lit}, nil
	case token.Ellipsis:
		p.next()
		return &ast.Constant{Base: ast.Base{Span: t.Span}, Value: ast.EllipsisValue{}, Raw: t.Lit}, nil
	case token.LParen:
		return p.parseParenAtom()
	case token.LBracket:
		return p.parseListAtom()
	case token.LBrace:
		return p.parseBraceAtom()
	}
	return nil, p.unexpected()
}

// parseParenAtom parses `(...)`: the empty tuple, a parenthesized group
// (transparent for spans), a parenthesized yield, a tuple display, or a
// generator expression.
func (p *parser) parseParenAtom() (ast.Expr, error) {
	lparen := p.next()
	start := lparen.Span.Start
	if p.at(token.RParen) {
		p.next()
		return &ast.Tuple{Base: p.base(start), Ctx: ast.Load}, nil
	}
	if p.at(token.KwYield) {
		y, err := p.parseYield()
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(token.RParen); err != nil {
			return nil, err
		}
		return y, nil
	}
	first, err := p.parseStarNamedExpression()
	if err != nil {
		return nil, err
	}
	_, firstStarred := first.(*ast.Starred)
	if p.at(token.KwFor) || (p.at(token.KwAsync) && p.peekKind(1) == token.KwFor) {
		if firstStarred {
			return nil, p.errorf(first.Pos(), "iterable unpacking cannot be used in comprehension")
		}
		generators, err := p.parseComprehensions()
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(token.RParen); err != nil {
			return nil, err
		}
		return &ast.GeneratorExp{Base: p.base(start), Elt: first, Generators: generators}, nil
	}
	if p.at(token.RParen) {
		p.next()
		if firstStarred {
			return nil, p.errorf(first.Pos(), "cannot use starred expression here")
		}
		return first, nil // group: inner node keeps its own span
	}
	elts := []ast.Expr{first}
	for p.accept(token.Comma) {
		if p.at(token.RParen) {
			break
		}
		e, err := p.parseStarNamedExpression()
		if err != nil {
			return nil, err
		}
		elts = append(elts, e)
	}
	if _, err := p.expect(token.RParen); err != nil {
		return nil, err
	}
	return &ast.Tuple{Base: p.base(start), Elts: elts, Ctx: ast.Load}, nil
}

func (p *parser) parseListAtom() (ast.Expr, error) {
	start := p.next().Span.Start
	if p.at(token.RBracket) {
		p.next()
		return &ast.List{Base: p.base(start), Ctx: ast.Load}, nil
	}
	first, err := p.parseStarNamedExpression()
	if err != nil {
		return nil, err
	}
	if p.at(token.KwFor) || (p.at(token.KwAsync) && p.peekKind(1) == token.KwFor) {
		if _, ok := first.(*ast.Starred); ok {
			return nil, p.errorf(first.Pos(), "iterable unpacking cannot be used in comprehension")
		}
		generators, err := p.parseComprehensions()
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(token.RBracket); err != nil {
			return nil, err
		}
		return &ast.ListComp{Base: p.base(start), Elt: first, Generators: generators}, nil
	}
	elts := []ast.Expr{first}
	for p.accept(token.Comma) {
		if p.at(token.RBracket) {
			break
		}
		e, err := p.parseStarNamedExpression()
		if err != nil {
			return nil, err
		}
		elts = append(elts, e)
	}
	if _, err := p.expect(token.RBracket); err != nil {
		return nil, err
	}
	return &ast.List{Base: p.base(start), Elts: elts, Ctx: ast.Load}, nil
}

// parseBraceAtom parses `{...}`: dict and set displays and their
// comprehensions.
func (p *parser) parseBraceAtom() (ast.Expr, error) {
	start := p.next().Span.Start
	if p.at(token.RBrace) {
		p.next()
		return &ast.Dict{Base: p.base(start)}, nil
	}
	if p.at(token.DoubleStar) {
		starPos := p.next().Span.Start
		v, err := p.parseBinary(1)
		if err != nil {
			return nil, err
		}
		if p.at(token.KwFor) || (p.at(token.KwAsync) && p.peekKind(1) == token.KwFor) {
			return nil, p.errorf(starPos, "dict unpacking cannot be used in dict comprehension")
		}
		return p.parseDictRest(start, []ast.Expr{nil}, []ast.Expr{v})
	}
	var first ast.Expr
	var err error
	if p.at(token.Star) {
		starStart := p.next().Span.Start
		v, err := p.parseBinary(1)
		if err != nil {
			return nil, err
		}
		first = &ast.Starred{Base: p.base(starStart), Value: v, Ctx: ast.Load}
	} else if p.at(token.Name) && p.peekKind(1) == token.ColonEq {
		if first, err = p.parseNamedExpression(); err != nil {
			return nil, err
		}
	} else {
		e, err := p.parseExpression()
		if err != nil {
			return nil, err
		}
		if p.at(token.ColonEq) {
			return nil, p.errorf(e.Pos(), "cannot use assignment expressions with %s", describeExpr(e))
		}
		if p.at(token.Colon) {
			p.next()
			value, err := p.parseExpression()
			if err != nil {
				return nil, err
			}
			if p.at(token.KwFor) || (p.at(token.KwAsync) && p.peekKind(1) == token.KwFor) {
				generators, err := p.parseComprehensions()
				if err != nil {
					return nil, err
				}
				if _, err := p.expect(token.RBrace); err != nil {
					return nil, err
				}
				return &ast.DictComp{Base: p.base(start), Key: e, Value: value, Generators: generators}, nil
			}
			return p.parseDictRest(start, []ast.Expr{e}, []ast.Expr{value})
		}
		first = e
	}
	// Set display or set comprehension.
	if p.at(token.KwFor) || (p.at(token.KwAsync) && p.peekKind(1) == token.KwFor) {
		if _, ok := first.(*ast.Starred); ok {
			return nil, p.errorf(first.Pos(), "iterable unpacking cannot be used in comprehension")
		}
		generators, err := p.parseComprehensions()
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(token.RBrace); err != nil {
			return nil, err
		}
		return &ast.SetComp{Base: p.base(start), Elt: first, Generators: generators}, nil
	}
	elts := []ast.Expr{first}
	for p.accept(token.Comma) {
		if p.at(token.RBrace) {
			break
		}
		e, err := p.parseStarNamedExpression()
		if err != nil {
			return nil, err
		}
		elts = append(elts, e)
	}
	if _, err := p.expect(token.RBrace); err != nil {
		return nil, err
	}
	return &ast.Set{Base: p.base(start), Elts: elts}, nil
}

// parseDictRest parses the remaining `key: value` / `**mapping` items of a
// dict display whose first item is already in keys/values, consuming '}'.
func (p *parser) parseDictRest(start token.Position, keys, values []ast.Expr) (ast.Expr, error) {
	for p.accept(token.Comma) {
		if p.at(token.RBrace) {
			break
		}
		if p.accept(token.DoubleStar) {
			v, err := p.parseBinary(1)
			if err != nil {
				return nil, err
			}
			keys = append(keys, nil)
			values = append(values, v)
			continue
		}
		k, err := p.parseExpression()
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(token.Colon); err != nil {
			return nil, err
		}
		v, err := p.parseExpression()
		if err != nil {
			return nil, err
		}
		keys = append(keys, k)
		values = append(values, v)
	}
	if _, err := p.expect(token.RBrace); err != nil {
		return nil, err
	}
	return &ast.Dict{Base: p.base(start), Keys: keys, Values: values}, nil
}

// parseYield parses `yield [star_expressions]` or `yield from expression`.
// It is called only where a yield expression is grammatically allowed
// (parenthesized groups and f-string replacement fields).
func (p *parser) parseYield() (ast.Expr, error) {
	start := p.next().Span.Start // 'yield'
	if p.accept(token.KwFrom) {
		v, err := p.parseExpression()
		if err != nil {
			return nil, err
		}
		return &ast.YieldFrom{Base: p.base(start), Value: v}, nil
	}
	if !canStartExpression(p.kind()) && !p.at(token.Star) {
		return &ast.Yield{Base: p.base(start)}, nil
	}
	v, err := p.parseStarExpressions()
	if err != nil {
		return nil, err
	}
	return &ast.Yield{Base: p.base(start), Value: v}, nil
}

// --- comprehensions ---

// parseComprehensions parses one or more `[async] for target in iter
// ['if' cond]*` clauses. The caller has verified the current token starts
// one.
func (p *parser) parseComprehensions() ([]*ast.Comprehension, error) {
	var generators []*ast.Comprehension
	for {
		start := p.tok().Span.Start
		isAsync := false
		if p.at(token.KwAsync) && p.peekKind(1) == token.KwFor {
			p.next()
			isAsync = true
		}
		p.next() // 'for'
		target, err := p.parseStarTargets()
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(token.KwIn); err != nil {
			return nil, err
		}
		iter, err := p.parseDisjunction()
		if err != nil {
			return nil, err
		}
		var ifs []ast.Expr
		for p.accept(token.KwIf) {
			cond, err := p.parseDisjunction()
			if err != nil {
				return nil, err
			}
			ifs = append(ifs, cond)
		}
		generators = append(generators, &ast.Comprehension{
			Base: p.base(start), Target: target, Iter: iter, Ifs: ifs, IsAsync: isAsync,
		})
		if !p.at(token.KwFor) && !(p.at(token.KwAsync) && p.peekKind(1) == token.KwFor) {
			return generators, nil
		}
	}
}

// --- assignment targets (comprehension `for` targets) ---

// canStartTarget reports whether k can begin a star_target.
func canStartTarget(k token.Kind) bool {
	switch k {
	case token.Star, token.Name, token.LParen, token.LBracket:
		return true
	}
	return canStartExpression(k)
}

// parseStarTargets parses `star_target (',' star_target)* [',']` with Store
// context, producing a Tuple when a comma appears.
func (p *parser) parseStarTargets() (ast.Expr, error) {
	start := p.tok().Span.Start
	first, err := p.parseStarTarget()
	if err != nil {
		return nil, err
	}
	// Note: a lone Starred target ("for *a in y") is valid here, matching
	// ast.parse; CPython rejects it only at compile time.
	if !p.at(token.Comma) {
		return first, nil
	}
	elts := []ast.Expr{first}
	for p.accept(token.Comma) {
		if !canStartTarget(p.kind()) {
			break // trailing comma
		}
		t, err := p.parseStarTarget()
		if err != nil {
			return nil, err
		}
		elts = append(elts, t)
	}
	return &ast.Tuple{Base: p.base(start), Elts: elts, Ctx: ast.Store}, nil
}

// parseStarTarget parses a single assignment target. Targets are parsed as
// primaries (an atom plus trailers, never consuming a binary operator such
// as the `in` of the enclosing comprehension) and then converted to Store
// context.
func (p *parser) parseStarTarget() (ast.Expr, error) {
	if p.at(token.Star) {
		start := p.next().Span.Start
		if p.at(token.Star) {
			return nil, p.unexpected()
		}
		v, err := p.parseStarTarget()
		if err != nil {
			return nil, err
		}
		return &ast.Starred{Base: p.base(start), Value: v, Ctx: ast.Store}, nil
	}
	start := p.tok().Span.Start
	node, err := p.parseAtom()
	if err != nil {
		return nil, err
	}
	node, err = p.parseTrailers(node, start)
	if err != nil {
		return nil, err
	}
	return p.toStoreTarget(node)
}

// toStoreTarget converts a Load-context expression into a Store target,
// validating that the expression kind is assignable.
func (p *parser) toStoreTarget(e ast.Expr) (ast.Expr, error) {
	switch n := e.(type) {
	case *ast.Name:
		n.Ctx = ast.Store
	case *ast.Attribute:
		n.Ctx = ast.Store
	case *ast.Subscript:
		n.Ctx = ast.Store
	case *ast.Starred:
		n.Ctx = ast.Store
		v, err := p.toStoreTarget(n.Value)
		if err != nil {
			return nil, err
		}
		n.Value = v
	case *ast.Tuple:
		n.Ctx = ast.Store
		for i, elt := range n.Elts {
			t, err := p.toStoreTarget(elt)
			if err != nil {
				return nil, err
			}
			n.Elts[i] = t
		}
	case *ast.List:
		n.Ctx = ast.Store
		for i, elt := range n.Elts {
			t, err := p.toStoreTarget(elt)
			if err != nil {
				return nil, err
			}
			n.Elts[i] = t
		}
	default:
		return nil, p.errorf(e.Pos(), "cannot assign to %s", describeExpr(e))
	}
	return e, nil
}

// --- lambda ---

// lambdef: 'lambda' [lambda_params] ':' expression
func (p *parser) parseLambda() (ast.Expr, error) {
	if err := p.enterRecursion(); err != nil {
		return nil, err
	}
	defer p.leaveRecursion()
	start := p.next().Span.Start // 'lambda'
	args, err := p.parseParams(token.Colon, false)
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(token.Colon); err != nil {
		return nil, err
	}
	body, err := p.parseExpression()
	if err != nil {
		return nil, err
	}
	return &ast.Lambda{Base: p.base(start), Args: args, Body: body}, nil
}

// parseParams parses a parameter list up to (not including) the terminator
// term (':' for lambda, ')' for def). Annotations are parsed only when
// allowAnnot is set (def); lambda parameters cannot carry them.
func (p *parser) parseParams(term token.Kind, allowAnnot bool) (*ast.Arguments, error) {
	paramsStart := p.tok().Span.Start
	args := &ast.Arguments{}
	seenSlash := false
	seenStar := false
	bareStar := false
	seenDefault := false
	for !p.at(term) {
		switch {
		case p.at(token.Slash):
			slashPos := p.next().Span.Start
			switch {
			case seenStar:
				return nil, p.errorf(slashPos, "/ must be ahead of *")
			case seenSlash:
				return nil, p.errorf(slashPos, "/ may appear only once")
			case len(args.Args) == 0:
				return nil, p.errorf(slashPos, "at least one argument must precede /")
			}
			seenSlash = true
			args.PosOnlyArgs = args.Args
			args.Args = nil
		case p.at(token.Star):
			starPos := p.next().Span.Start
			if seenStar {
				return nil, p.errorf(starPos, "* may appear only once")
			}
			seenStar = true
			if p.at(token.Comma) || p.at(term) {
				bareStar = true
			} else {
				a, err := p.parseParam(allowAnnot, true)
				if err != nil {
					return nil, err
				}
				args.VarArg = a
			}
		case p.at(token.DoubleStar):
			p.next()
			a, err := p.parseParam(allowAnnot, false)
			if err != nil {
				return nil, err
			}
			args.KwArg = a
			if p.accept(token.Comma) && !p.at(term) {
				return nil, p.errorf(p.tok().Span.Start, "arguments cannot follow var-keyword argument")
			}
			if !p.at(term) {
				return nil, p.unexpected()
			}
			continue
		case p.at(token.Name):
			if args.KwArg != nil {
				return nil, p.errorf(p.tok().Span.Start, "arguments cannot follow var-keyword argument")
			}
			a, err := p.parseParam(allowAnnot, false)
			if err != nil {
				return nil, err
			}
			var deflt ast.Expr
			if p.accept(token.Eq) {
				if deflt, err = p.parseExpression(); err != nil {
					return nil, err
				}
			}
			if seenStar {
				args.KwOnlyArgs = append(args.KwOnlyArgs, a)
				args.KwDefaults = append(args.KwDefaults, deflt)
			} else {
				if deflt == nil && seenDefault {
					return nil, p.errorf(a.Pos(),
						"parameter without a default follows parameter with a default")
				}
				if deflt != nil {
					seenDefault = true
					args.Defaults = append(args.Defaults, deflt)
				}
				args.Args = append(args.Args, a)
			}
		default:
			return nil, p.unexpected()
		}
		if !p.accept(token.Comma) {
			break
		}
	}
	if bareStar && len(args.KwOnlyArgs) == 0 {
		return nil, p.errorf(p.tok().Span.Start, "named arguments must follow bare *")
	}
	args.Base = p.base(paramsStart)
	return args, nil
}

// parseParam parses one parameter name with an optional annotation. The arg
// node's span extends over the annotation, matching CPython. starAnnot
// permits a PEP 646 starred annotation (`*args: *Ts`), valid only for the
// vararg.
func (p *parser) parseParam(allowAnnot, starAnnot bool) (*ast.Arg, error) {
	nameTok, err := p.expect(token.Name)
	if err != nil {
		return nil, err
	}
	a := &ast.Arg{Base: ast.Base{Span: nameTok.Span}, Arg: nameTok.Lit}
	if allowAnnot && p.at(token.Colon) {
		p.next()
		var ann ast.Expr
		if starAnnot && p.at(token.Star) {
			starPos := p.next().Span.Start
			v, err := p.parseBinary(1)
			if err != nil {
				return nil, err
			}
			ann = &ast.Starred{Base: p.base(starPos), Value: v, Ctx: ast.Load}
		} else if ann, err = p.parseExpression(); err != nil {
			return nil, err
		}
		a.Annotation = ann
		a.Base = ast.Base{Span: token.Span{Start: nameTok.Span.Start, End: p.prevEnd}}
	}
	return a, nil
}

// describeExpr names an expression kind for error messages, loosely
// following CPython's phrasing.
func describeExpr(e ast.Expr) string {
	switch e.(type) {
	case *ast.Attribute:
		return "attribute"
	case *ast.Subscript:
		return "subscript"
	case *ast.Constant:
		return "literal"
	case *ast.Call:
		return "function call"
	case *ast.GeneratorExp:
		return "generator expression"
	case *ast.Tuple:
		return "tuple"
	case *ast.List:
		return "list"
	case *ast.Starred:
		return "starred expression"
	case *ast.NamedExpr:
		return "named expression"
	case *ast.Lambda:
		return "lambda"
	}
	return "expression"
}
