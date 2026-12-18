package parser

// Statement parsing, following the statement rules of CPython's
// Grammar/python.gram. Compound-statement spans end at the last statement of
// the last block (never at the NEWLINE/DEDENT tokens), matching CPython.

import (
	"github.com/keejkrej/quickpy/internal/python/ast"
	"github.com/keejkrej/quickpy/internal/python/token"
)

func spanBetween(start, end token.Position) ast.Base {
	return ast.Base{Span: token.Span{Start: start, End: end}}
}

// parseStatement parses one statement, returning several nodes for a
// semicolon-separated simple-statement line.
func (p *parser) parseStatement() ([]ast.Stmt, error) {
	switch p.kind() {
	case token.KwIf:
		return p.compound(p.parseIf())
	case token.KwWhile:
		return p.compound(p.parseWhile())
	case token.KwFor:
		return p.compound(p.parseFor(p.tok().Span.Start, false))
	case token.KwTry:
		return p.compound(p.parseTry())
	case token.KwWith:
		return p.compound(p.parseWith(p.tok().Span.Start, false))
	case token.KwDef:
		return p.compound(p.parseFunctionDef(nil, p.tok().Span.Start, false))
	case token.KwClass:
		return p.compound(p.parseClassDef(nil, p.tok().Span.Start))
	case token.At:
		return p.compound(p.parseDecorated())
	case token.KwAsync:
		return p.compound(p.parseAsyncStatement())
	case token.Name:
		// Soft keyword: a statement-initial `match` starts a match statement
		// when the whole `match subject: NEWLINE` shape parses as one
		// (PEG-style ordered choice via backtracking).
		if p.tok().Lit == "match" {
			if k := p.peekKind(1); canStartExpression(k) || k == token.Star {
				s, ok, err := p.tryParseMatch()
				if err != nil {
					return nil, err
				}
				if ok {
					return []ast.Stmt{s}, nil
				}
			}
		}
	}
	return p.parseSimpleStmts()
}

func (p *parser) compound(s ast.Stmt, err error) ([]ast.Stmt, error) {
	if err != nil {
		return nil, err
	}
	return []ast.Stmt{s}, nil
}

// parseBlock parses the suite after a compound statement's ':': either
// `NEWLINE INDENT statement+ DEDENT` or same-line simple statements.
func (p *parser) parseBlock() ([]ast.Stmt, error) {
	if p.accept(token.Newline) {
		if !p.accept(token.Indent) {
			return nil, p.errorf(p.tok().Span.Start, "expected an indented block")
		}
		var stmts []ast.Stmt
		for !p.at(token.Dedent) && !p.at(token.EndMarker) {
			ss, err := p.parseStatement()
			if err != nil {
				return nil, err
			}
			stmts = append(stmts, ss...)
		}
		if _, err := p.expect(token.Dedent); err != nil {
			return nil, err
		}
		return stmts, nil
	}
	return p.parseSimpleStmts()
}

// parseSimpleStmts parses one or more ';'-separated simple statements and
// the terminating NEWLINE.
func (p *parser) parseSimpleStmts() ([]ast.Stmt, error) {
	var stmts []ast.Stmt
	for {
		s, err := p.parseSimpleStmt()
		if err != nil {
			return nil, err
		}
		stmts = append(stmts, s)
		if !p.accept(token.Semi) {
			break
		}
		if p.at(token.Newline) || p.at(token.EndMarker) {
			break
		}
	}
	if !p.accept(token.Newline) && !p.at(token.EndMarker) {
		return nil, p.unexpected()
	}
	return stmts, nil
}

// atSimpleStmtEnd reports whether the current token terminates a simple
// statement (used for the optional operands of return/raise/del).
func (p *parser) atSimpleStmtEnd() bool {
	switch p.kind() {
	case token.Newline, token.Semi, token.EndMarker:
		return true
	}
	return false
}

func (p *parser) parseSimpleStmt() (ast.Stmt, error) {
	start := p.tok().Span.Start
	switch p.kind() {
	case token.KwPass:
		p.next()
		return &ast.Pass{Base: p.base(start)}, nil
	case token.KwBreak:
		p.next()
		return &ast.Break{Base: p.base(start)}, nil
	case token.KwContinue:
		p.next()
		return &ast.Continue{Base: p.base(start)}, nil
	case token.KwReturn:
		p.next()
		var value ast.Expr
		if !p.atSimpleStmtEnd() {
			var err error
			if value, err = p.parseStarExpressions(); err != nil {
				return nil, err
			}
		}
		return &ast.Return{Base: p.base(start), Value: value}, nil
	case token.KwRaise:
		p.next()
		var exc, cause ast.Expr
		if !p.atSimpleStmtEnd() {
			var err error
			if exc, err = p.parseExpression(); err != nil {
				return nil, err
			}
			if p.accept(token.KwFrom) {
				if cause, err = p.parseExpression(); err != nil {
					return nil, err
				}
			}
		}
		return &ast.Raise{Base: p.base(start), Exc: exc, Cause: cause}, nil
	case token.KwGlobal:
		p.next()
		names, err := p.parseNameList()
		if err != nil {
			return nil, err
		}
		return &ast.Global{Base: p.base(start), Names: names}, nil
	case token.KwNonlocal:
		p.next()
		names, err := p.parseNameList()
		if err != nil {
			return nil, err
		}
		return &ast.Nonlocal{Base: p.base(start), Names: names}, nil
	case token.KwImport:
		return p.parseImport()
	case token.KwFrom:
		return p.parseImportFrom()
	case token.KwDel:
		return p.parseDelete()
	case token.KwAssert:
		p.next()
		test, err := p.parseExpression()
		if err != nil {
			return nil, err
		}
		var msg ast.Expr
		if p.accept(token.Comma) {
			if msg, err = p.parseExpression(); err != nil {
				return nil, err
			}
		}
		return &ast.Assert{Base: p.base(start), Test: test, Msg: msg}, nil
	case token.KwYield:
		y, err := p.parseYield()
		if err != nil {
			return nil, err
		}
		return &ast.ExprStmt{Base: p.base(start), Value: y}, nil
	case token.Name:
		// Soft keyword: `type NAME [...]= ...` is a type-alias statement;
		// anything else (`type(x)`, `type = 1`) is an expression statement.
		if p.tok().Lit == "type" && p.peekKind(1) == token.Name &&
			(p.peekKind(2) == token.Eq || p.peekKind(2) == token.LBracket) {
			return p.parseTypeAlias()
		}
	}
	return p.parseExprOrAssign()
}

func (p *parser) parseNameList() ([]string, error) {
	t, err := p.expect(token.Name)
	if err != nil {
		return nil, err
	}
	names := []string{t.Lit}
	for p.accept(token.Comma) {
		if t, err = p.expect(token.Name); err != nil {
			return nil, err
		}
		names = append(names, t.Lit)
	}
	return names, nil
}

// augOps maps augmented-assignment tokens to their operator.
var augOps = map[token.Kind]ast.Operator{
	token.PlusEq:        ast.Add,
	token.MinusEq:       ast.Sub,
	token.StarEq:        ast.Mult,
	token.AtEq:          ast.MatMult,
	token.SlashEq:       ast.Div,
	token.PercentEq:     ast.Mod,
	token.AmperEq:       ast.BitAnd,
	token.VBarEq:        ast.BitOr,
	token.CaretEq:       ast.BitXor,
	token.LShiftEq:      ast.LShift,
	token.RShiftEq:      ast.RShift,
	token.DoubleStarEq:  ast.Pow,
	token.DoubleSlashEq: ast.FloorDiv,
}

// parseAssignRHS parses the right-hand side of an assignment:
// yield_expr | star_expressions.
func (p *parser) parseAssignRHS() (ast.Expr, error) {
	if p.at(token.KwYield) {
		return p.parseYield()
	}
	return p.parseStarExpressions()
}

// parseExprOrAssign parses an expression statement or the assignment forms
// (chained `=`, augmented, annotated). The first expression is parsed in Load
// context and converted when an assignment operator follows, mirroring
// CPython's set_context.
func (p *parser) parseExprOrAssign() (ast.Stmt, error) {
	start := p.tok().Span.Start
	first, err := p.parseStarExpressions()
	if err != nil {
		return nil, err
	}
	switch {
	case p.at(token.Eq):
		exprs := []ast.Expr{first}
		for p.accept(token.Eq) {
			e, err := p.parseAssignRHS()
			if err != nil {
				return nil, err
			}
			exprs = append(exprs, e)
		}
		targets := exprs[: len(exprs)-1 : len(exprs)-1]
		for i, t := range targets {
			if targets[i], err = p.toStoreTarget(t); err != nil {
				return nil, err
			}
		}
		return &ast.Assign{Base: p.base(start), Targets: targets, Value: exprs[len(exprs)-1]}, nil
	case p.at(token.Colon):
		simple := false
		switch first.(type) {
		case *ast.Name:
			simple = first.Pos() == start // parenthesized targets are not "simple"
		case *ast.Attribute, *ast.Subscript:
		case *ast.Tuple:
			return nil, p.errorf(first.Pos(), "only single target (not tuple) can be annotated")
		case *ast.List:
			return nil, p.errorf(first.Pos(), "only single target (not list) can be annotated")
		default:
			return nil, p.errorf(first.Pos(), "illegal target for annotation")
		}
		target, err := p.toStoreTarget(first)
		if err != nil {
			return nil, err
		}
		p.next() // ':'
		annotation, err := p.parseExpression()
		if err != nil {
			return nil, err
		}
		var value ast.Expr
		if p.accept(token.Eq) {
			if value, err = p.parseAssignRHS(); err != nil {
				return nil, err
			}
		}
		return &ast.AnnAssign{
			Base: p.base(start), Target: target, Annotation: annotation,
			Value: value, Simple: simple,
		}, nil
	}
	if op, ok := augOps[p.kind()]; ok {
		switch first.(type) {
		case *ast.Name, *ast.Attribute, *ast.Subscript:
		default:
			return nil, p.errorf(first.Pos(),
				"'%s' is an illegal expression for augmented assignment", describeExpr(first))
		}
		target, err := p.toStoreTarget(first)
		if err != nil {
			return nil, err
		}
		p.next() // the augmented-assignment operator
		value, err := p.parseAssignRHS()
		if err != nil {
			return nil, err
		}
		return &ast.AugAssign{Base: p.base(start), Target: target, Op: op, Value: value}, nil
	}
	return &ast.ExprStmt{Base: p.base(start), Value: first}, nil
}

// --- del / import / type alias ---

func (p *parser) parseDelete() (ast.Stmt, error) {
	start := p.next().Span.Start // 'del'
	var targets []ast.Expr
	for {
		t, err := p.parseDelTarget()
		if err != nil {
			return nil, err
		}
		targets = append(targets, t)
		if !p.accept(token.Comma) {
			break
		}
		if p.atSimpleStmtEnd() {
			break // trailing comma
		}
	}
	return &ast.Delete{Base: p.base(start), Targets: targets}, nil
}

// parseDelTarget parses one del target: a primary (atom plus trailers)
// converted to Del context.
func (p *parser) parseDelTarget() (ast.Expr, error) {
	start := p.tok().Span.Start
	node, err := p.parseAtom()
	if err != nil {
		return nil, err
	}
	if node, err = p.parseTrailers(node, start); err != nil {
		return nil, err
	}
	return p.toDelTarget(node)
}

// toDelTarget converts a Load-context expression into a Del target,
// validating that the expression kind is deletable.
func (p *parser) toDelTarget(e ast.Expr) (ast.Expr, error) {
	switch n := e.(type) {
	case *ast.Name:
		n.Ctx = ast.Del
	case *ast.Attribute:
		n.Ctx = ast.Del
	case *ast.Subscript:
		n.Ctx = ast.Del
	case *ast.Tuple:
		n.Ctx = ast.Del
		for i, elt := range n.Elts {
			t, err := p.toDelTarget(elt)
			if err != nil {
				return nil, err
			}
			n.Elts[i] = t
		}
	case *ast.List:
		n.Ctx = ast.Del
		for i, elt := range n.Elts {
			t, err := p.toDelTarget(elt)
			if err != nil {
				return nil, err
			}
			n.Elts[i] = t
		}
	case *ast.Starred:
		return nil, p.errorf(e.Pos(), "cannot delete starred")
	default:
		return nil, p.errorf(e.Pos(), "cannot delete %s", describeExpr(e))
	}
	return e, nil
}

func (p *parser) parseImport() (ast.Stmt, error) {
	start := p.next().Span.Start // 'import'
	var names []*ast.Alias
	for {
		a, err := p.parseDottedAsName()
		if err != nil {
			return nil, err
		}
		names = append(names, a)
		if !p.accept(token.Comma) {
			break
		}
	}
	return &ast.Import{Base: p.base(start), Names: names}, nil
}

func (p *parser) parseDottedAsName() (*ast.Alias, error) {
	start := p.tok().Span.Start
	name, err := p.parseDottedName()
	if err != nil {
		return nil, err
	}
	asname := ""
	if p.accept(token.KwAs) {
		t, err := p.expect(token.Name)
		if err != nil {
			return nil, err
		}
		asname = t.Lit
	}
	return &ast.Alias{Base: p.base(start), Name: name, AsName: asname}, nil
}

func (p *parser) parseDottedName() (string, error) {
	t, err := p.expect(token.Name)
	if err != nil {
		return "", err
	}
	name := t.Lit
	for p.accept(token.Dot) {
		if t, err = p.expect(token.Name); err != nil {
			return "", err
		}
		name += "." + t.Lit
	}
	return name, nil
}

func (p *parser) parseImportFrom() (ast.Stmt, error) {
	start := p.next().Span.Start // 'from'
	level := 0
	for {
		if p.accept(token.Dot) {
			level++
		} else if p.accept(token.Ellipsis) {
			level += 3
		} else {
			break
		}
	}
	module := ""
	if p.at(token.Name) {
		var err error
		if module, err = p.parseDottedName(); err != nil {
			return nil, err
		}
	} else if level == 0 {
		return nil, p.errorf(p.tok().Span.Start, "expected module name")
	}
	if _, err := p.expect(token.KwImport); err != nil {
		return nil, err
	}
	var names []*ast.Alias
	switch {
	case p.at(token.Star):
		t := p.next()
		names = []*ast.Alias{{Base: ast.Base{Span: t.Span}, Name: "*"}}
	case p.accept(token.LParen):
		for !p.at(token.RParen) {
			a, err := p.parseImportFromAsName()
			if err != nil {
				return nil, err
			}
			names = append(names, a)
			if !p.accept(token.Comma) {
				break
			}
		}
		if len(names) == 0 {
			return nil, p.unexpected()
		}
		if _, err := p.expect(token.RParen); err != nil {
			return nil, err
		}
	default:
		for {
			a, err := p.parseImportFromAsName()
			if err != nil {
				return nil, err
			}
			names = append(names, a)
			if !p.accept(token.Comma) {
				break
			}
			if !p.at(token.Name) {
				return nil, p.errorf(p.tok().Span.Start,
					"trailing comma not allowed without surrounding parentheses")
			}
		}
	}
	return &ast.ImportFrom{Base: p.base(start), Module: module, Names: names, Level: level}, nil
}

func (p *parser) parseImportFromAsName() (*ast.Alias, error) {
	start := p.tok().Span.Start
	t, err := p.expect(token.Name)
	if err != nil {
		return nil, err
	}
	asname := ""
	if p.accept(token.KwAs) {
		t2, err := p.expect(token.Name)
		if err != nil {
			return nil, err
		}
		asname = t2.Lit
	}
	return &ast.Alias{Base: p.base(start), Name: t.Lit, AsName: asname}, nil
}

// parseTypeAlias parses `type NAME [type_params] = expression` (PEP 695).
// The caller has verified the soft-keyword lookahead.
func (p *parser) parseTypeAlias() (ast.Stmt, error) {
	start := p.next().Span.Start // 'type'
	t, err := p.expect(token.Name)
	if err != nil {
		return nil, err
	}
	name := &ast.Name{Base: ast.Base{Span: t.Span}, Id: t.Lit, Ctx: ast.Store}
	var typeParams []ast.TypeParam
	if p.at(token.LBracket) {
		if typeParams, err = p.parseTypeParams(); err != nil {
			return nil, err
		}
	}
	if _, err := p.expect(token.Eq); err != nil {
		return nil, err
	}
	value, err := p.parseExpression()
	if err != nil {
		return nil, err
	}
	return &ast.TypeAlias{Base: p.base(start), Name: name, TypeParams: typeParams, Value: value}, nil
}

// parseTypeParams parses a PEP 695 `[T, *Ts, **P]` type parameter list,
// including PEP 696 defaults.
func (p *parser) parseTypeParams() ([]ast.TypeParam, error) {
	p.next() // '['
	var out []ast.TypeParam
	for {
		start := p.tok().Span.Start
		var tp ast.TypeParam
		switch {
		case p.accept(token.Star):
			t, err := p.expect(token.Name)
			if err != nil {
				return nil, err
			}
			if p.at(token.Colon) {
				return nil, p.errorf(p.tok().Span.Start, "cannot use bound with TypeVarTuple")
			}
			var deflt ast.Expr
			if p.accept(token.Eq) {
				if deflt, err = p.parseStarExpression(); err != nil {
					return nil, err
				}
			}
			tp = &ast.TypeVarTuple{Base: p.base(start), Name: t.Lit, DefaultValue: deflt}
		case p.accept(token.DoubleStar):
			t, err := p.expect(token.Name)
			if err != nil {
				return nil, err
			}
			if p.at(token.Colon) {
				return nil, p.errorf(p.tok().Span.Start, "cannot use bound with ParamSpec")
			}
			var deflt ast.Expr
			if p.accept(token.Eq) {
				if deflt, err = p.parseExpression(); err != nil {
					return nil, err
				}
			}
			tp = &ast.ParamSpec{Base: p.base(start), Name: t.Lit, DefaultValue: deflt}
		default:
			t, err := p.expect(token.Name)
			if err != nil {
				return nil, err
			}
			var bound, deflt ast.Expr
			if p.accept(token.Colon) {
				if bound, err = p.parseExpression(); err != nil {
					return nil, err
				}
			}
			if p.accept(token.Eq) {
				if deflt, err = p.parseExpression(); err != nil {
					return nil, err
				}
			}
			tp = &ast.TypeVar{Base: p.base(start), Name: t.Lit, Bound: bound, DefaultValue: deflt}
		}
		out = append(out, tp)
		if !p.accept(token.Comma) {
			break
		}
		if p.at(token.RBracket) {
			break // trailing comma
		}
	}
	if _, err := p.expect(token.RBracket); err != nil {
		return nil, err
	}
	return out, nil
}

// --- compound statements ---

func (p *parser) parseIf() (ast.Stmt, error) {
	start := p.next().Span.Start // 'if' (or 'elif' in a chain)
	test, err := p.parseNamedExpression()
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(token.Colon); err != nil {
		return nil, err
	}
	body, err := p.parseBlock()
	if err != nil {
		return nil, err
	}
	var orelse []ast.Stmt
	switch {
	case p.at(token.KwElif):
		if err := p.enterRecursion(); err != nil {
			return nil, err
		}
		defer p.leaveRecursion()
		s, err := p.parseIf()
		if err != nil {
			return nil, err
		}
		orelse = []ast.Stmt{s}
	case p.accept(token.KwElse):
		if _, err := p.expect(token.Colon); err != nil {
			return nil, err
		}
		if orelse, err = p.parseBlock(); err != nil {
			return nil, err
		}
	}
	return &ast.If{Base: spanBetween(start, p.lastEnd), Test: test, Body: body, OrElse: orelse}, nil
}

func (p *parser) parseWhile() (ast.Stmt, error) {
	start := p.next().Span.Start // 'while'
	test, err := p.parseNamedExpression()
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(token.Colon); err != nil {
		return nil, err
	}
	body, err := p.parseBlock()
	if err != nil {
		return nil, err
	}
	orelse, err := p.parseOptionalElse()
	if err != nil {
		return nil, err
	}
	return &ast.While{Base: spanBetween(start, p.lastEnd), Test: test, Body: body, OrElse: orelse}, nil
}

func (p *parser) parseOptionalElse() ([]ast.Stmt, error) {
	if !p.accept(token.KwElse) {
		return nil, nil
	}
	if _, err := p.expect(token.Colon); err != nil {
		return nil, err
	}
	return p.parseBlock()
}

// parseFor parses a for statement; start is the position of 'for' or of a
// preceding 'async'.
func (p *parser) parseFor(start token.Position, isAsync bool) (ast.Stmt, error) {
	p.next() // 'for'
	target, err := p.parseStarTargets()
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(token.KwIn); err != nil {
		return nil, err
	}
	iter, err := p.parseStarExpressions()
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(token.Colon); err != nil {
		return nil, err
	}
	body, err := p.parseBlock()
	if err != nil {
		return nil, err
	}
	orelse, err := p.parseOptionalElse()
	if err != nil {
		return nil, err
	}
	base := spanBetween(start, p.lastEnd)
	if isAsync {
		return &ast.AsyncFor{Base: base, Target: target, Iter: iter, Body: body, OrElse: orelse}, nil
	}
	return &ast.For{Base: base, Target: target, Iter: iter, Body: body, OrElse: orelse}, nil
}

// parseWith parses a with statement; start is the position of 'with' or of a
// preceding 'async'.
func (p *parser) parseWith(start token.Position, isAsync bool) (ast.Stmt, error) {
	p.next() // 'with'
	var items []*ast.WithItem
	if p.at(token.LParen) {
		items = p.tryParenWithItems()
	}
	if items == nil {
		for {
			it, err := p.parseWithItem()
			if err != nil {
				return nil, err
			}
			items = append(items, it)
			if !p.accept(token.Comma) {
				break
			}
		}
	}
	if _, err := p.expect(token.Colon); err != nil {
		return nil, err
	}
	body, err := p.parseBlock()
	if err != nil {
		return nil, err
	}
	base := spanBetween(start, p.lastEnd)
	if isAsync {
		return &ast.AsyncWith{Base: base, Items: items, Body: body}, nil
	}
	return &ast.With{Base: base, Items: items, Body: body}, nil
}

// tryParenWithItems speculatively parses `'(' with_item (',' with_item)*
// ','? ')'` followed by ':'. It returns nil with the cursor restored when
// the source doesn't match, in which case the '(' opens the first item's
// expression (e.g. `with (a, b) as c:`).
func (p *parser) tryParenWithItems() []*ast.WithItem {
	st := p.save()
	p.next() // '('
	var items []*ast.WithItem
	for !p.at(token.RParen) {
		it, err := p.parseWithItem()
		if err != nil {
			p.restore(st)
			return nil
		}
		items = append(items, it)
		if !p.accept(token.Comma) {
			break
		}
	}
	if len(items) == 0 || !p.accept(token.RParen) || !p.at(token.Colon) {
		p.restore(st)
		return nil
	}
	return items
}

func (p *parser) parseWithItem() (*ast.WithItem, error) {
	start := p.tok().Span.Start
	ctx, err := p.parseExpression()
	if err != nil {
		return nil, err
	}
	var vars ast.Expr
	if p.accept(token.KwAs) {
		if vars, err = p.parseStarTarget(); err != nil {
			return nil, err
		}
	}
	return &ast.WithItem{Base: p.base(start), ContextExpr: ctx, OptionalVars: vars}, nil
}

func (p *parser) parseTry() (ast.Stmt, error) {
	start := p.next().Span.Start // 'try'
	if _, err := p.expect(token.Colon); err != nil {
		return nil, err
	}
	body, err := p.parseBlock()
	if err != nil {
		return nil, err
	}
	var handlers []*ast.ExceptHandler
	isStar := false
	sawBare := false
	for p.at(token.KwExcept) {
		hStart := p.next().Span.Start
		star := p.accept(token.Star)
		if len(handlers) == 0 {
			isStar = star
		} else if star != isStar {
			return nil, p.errorf(hStart, "cannot have both 'except' and 'except*' on the same 'try'")
		}
		if sawBare {
			return nil, p.errorf(hStart, "default 'except:' must be last")
		}
		var typ ast.Expr
		name := ""
		if star || !p.at(token.Colon) {
			if typ, err = p.parseExpression(); err != nil {
				return nil, err
			}
			if p.accept(token.KwAs) {
				t, err := p.expect(token.Name)
				if err != nil {
					return nil, err
				}
				name = t.Lit
			}
		} else {
			sawBare = true
		}
		if _, err := p.expect(token.Colon); err != nil {
			return nil, err
		}
		hBody, err := p.parseBlock()
		if err != nil {
			return nil, err
		}
		handlers = append(handlers, &ast.ExceptHandler{
			Base: spanBetween(hStart, p.lastEnd), Type: typ, Name: name, Body: hBody,
		})
	}
	if len(handlers) == 0 && !p.at(token.KwFinally) {
		return nil, p.errorf(p.tok().Span.Start, "expected 'except' or 'finally' block")
	}
	orelse, err := p.parseOptionalElse()
	if err != nil {
		return nil, err
	}
	var finalBody []ast.Stmt
	if p.accept(token.KwFinally) {
		if _, err := p.expect(token.Colon); err != nil {
			return nil, err
		}
		if finalBody, err = p.parseBlock(); err != nil {
			return nil, err
		}
	}
	base := spanBetween(start, p.lastEnd)
	if isStar {
		return &ast.TryStar{Base: base, Body: body, Handlers: handlers, OrElse: orelse, FinalBody: finalBody}, nil
	}
	return &ast.Try{Base: base, Body: body, Handlers: handlers, OrElse: orelse, FinalBody: finalBody}, nil
}

// --- function and class definitions ---

// parseDecorated parses `('@' named_expression NEWLINE)+` followed by a
// def, async def, or class statement.
func (p *parser) parseDecorated() (ast.Stmt, error) {
	var decorators []ast.Expr
	for p.at(token.At) {
		p.next()
		e, err := p.parseNamedExpression()
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(token.Newline); err != nil {
			return nil, err
		}
		decorators = append(decorators, e)
	}
	switch p.kind() {
	case token.KwDef:
		return p.parseFunctionDef(decorators, p.tok().Span.Start, false)
	case token.KwClass:
		return p.parseClassDef(decorators, p.tok().Span.Start)
	case token.KwAsync:
		start := p.next().Span.Start
		if !p.at(token.KwDef) {
			return nil, p.unexpected()
		}
		return p.parseFunctionDef(decorators, start, true)
	}
	return nil, p.unexpected()
}

// parseFunctionDef parses a def statement; start is the position of 'def' or
// of a preceding 'async' (decorators do not extend the span).
func (p *parser) parseFunctionDef(decorators []ast.Expr, start token.Position, isAsync bool) (ast.Stmt, error) {
	p.next() // 'def'
	nameTok, err := p.expect(token.Name)
	if err != nil {
		return nil, err
	}
	var typeParams []ast.TypeParam
	if p.at(token.LBracket) {
		if typeParams, err = p.parseTypeParams(); err != nil {
			return nil, err
		}
	}
	if _, err := p.expect(token.LParen); err != nil {
		return nil, err
	}
	args, err := p.parseParams(token.RParen, true)
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(token.RParen); err != nil {
		return nil, err
	}
	var returns ast.Expr
	if p.accept(token.RArrow) {
		if returns, err = p.parseExpression(); err != nil {
			return nil, err
		}
	}
	if _, err := p.expect(token.Colon); err != nil {
		return nil, err
	}
	body, err := p.parseBlock()
	if err != nil {
		return nil, err
	}
	base := spanBetween(start, p.lastEnd)
	if isAsync {
		return &ast.AsyncFunctionDef{
			Base: base, Name: nameTok.Lit, Args: args, Body: body,
			DecoratorList: decorators, Returns: returns, TypeParams: typeParams,
		}, nil
	}
	return &ast.FunctionDef{
		Base: base, Name: nameTok.Lit, Args: args, Body: body,
		DecoratorList: decorators, Returns: returns, TypeParams: typeParams,
	}, nil
}

func (p *parser) parseClassDef(decorators []ast.Expr, start token.Position) (ast.Stmt, error) {
	p.next() // 'class'
	nameTok, err := p.expect(token.Name)
	if err != nil {
		return nil, err
	}
	var typeParams []ast.TypeParam
	if p.at(token.LBracket) {
		if typeParams, err = p.parseTypeParams(); err != nil {
			return nil, err
		}
	}
	var bases []ast.Expr
	var keywords []*ast.Keyword
	if p.at(token.LParen) {
		lparen := p.next()
		if bases, keywords, err = p.parseCallArgs(lparen, false); err != nil {
			return nil, err
		}
	}
	if _, err := p.expect(token.Colon); err != nil {
		return nil, err
	}
	body, err := p.parseBlock()
	if err != nil {
		return nil, err
	}
	return &ast.ClassDef{
		Base: spanBetween(start, p.lastEnd), Name: nameTok.Lit,
		Bases: bases, Keywords: keywords, Body: body,
		DecoratorList: decorators, TypeParams: typeParams,
	}, nil
}

func (p *parser) parseAsyncStatement() (ast.Stmt, error) {
	start := p.next().Span.Start // 'async'
	switch p.kind() {
	case token.KwDef:
		return p.parseFunctionDef(nil, start, true)
	case token.KwFor:
		return p.parseFor(start, true)
	case token.KwWith:
		return p.parseWith(start, true)
	}
	return nil, p.unexpected()
}

// --- match statement ---

// tryParseMatch speculatively parses a match statement. It backtracks and
// reports ok=false when `match` turns out to be an ordinary name (e.g.
// `match(x)` or `match = 1`); after `match subject : NEWLINE` has been seen
// the parse is committed and errors are final.
func (p *parser) tryParseMatch() (ast.Stmt, bool, error) {
	st := p.save()
	start := p.next().Span.Start // 'match'
	subject, err := p.parseMatchSubject()
	if err != nil || !p.accept(token.Colon) || !p.at(token.Newline) {
		p.restore(st)
		return nil, false, nil
	}
	p.next() // NEWLINE; committed from here on
	if !p.accept(token.Indent) {
		return nil, false, p.errorf(p.tok().Span.Start, "expected an indented block after 'match' statement")
	}
	var cases []*ast.MatchCase
	for p.at(token.Name) && p.tok().Lit == "case" {
		c, err := p.parseCaseBlock()
		if err != nil {
			return nil, false, err
		}
		cases = append(cases, c)
	}
	if len(cases) == 0 {
		return nil, false, p.errorf(p.tok().Span.Start, "expected 'case' block")
	}
	if !p.accept(token.Dedent) {
		return nil, false, p.unexpected()
	}
	return &ast.Match{Base: spanBetween(start, p.lastEnd), Subject: subject, Cases: cases}, true, nil
}

// parseMatchSubject parses the subject of a match statement:
// star_named_expression ',' star_named_expressions? | named_expression.
func (p *parser) parseMatchSubject() (ast.Expr, error) {
	start := p.tok().Span.Start
	first, err := p.parseStarNamedExpression()
	if err != nil {
		return nil, err
	}
	if !p.at(token.Comma) {
		if _, ok := first.(*ast.Starred); ok {
			return nil, p.unexpected() // a lone starred subject needs a comma
		}
		return first, nil
	}
	elts := []ast.Expr{first}
	for p.accept(token.Comma) {
		if !canStartExpression(p.kind()) && !p.at(token.Star) {
			break
		}
		e, err := p.parseStarNamedExpression()
		if err != nil {
			return nil, err
		}
		elts = append(elts, e)
	}
	return &ast.Tuple{Base: p.base(start), Elts: elts, Ctx: ast.Load}, nil
}

func (p *parser) parseCaseBlock() (*ast.MatchCase, error) {
	start := p.next().Span.Start // 'case'
	pattern, err := p.parseOpenPatterns()
	if err != nil {
		return nil, err
	}
	var guard ast.Expr
	if p.accept(token.KwIf) {
		if guard, err = p.parseNamedExpression(); err != nil {
			return nil, err
		}
	}
	if _, err := p.expect(token.Colon); err != nil {
		return nil, err
	}
	body, err := p.parseBlock()
	if err != nil {
		return nil, err
	}
	return &ast.MatchCase{
		Base: spanBetween(start, p.lastEnd), Pattern: pattern, Guard: guard, Body: body,
	}, nil
}
