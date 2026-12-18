package parser

import (
	"strings"

	"github.com/keejkrej/quickpy/internal/python/ast"
	"github.com/keejkrej/quickpy/internal/python/token"
)

// strPiece is a decoded run of literal string text with its source span: a
// whole plain-string token, a run of adjacent FSTRING_MIDDLE tokens, or the
// self-documenting text of a `{expr=}` debug field.
type strPiece struct {
	val  string
	span token.Span
	isU  bool
}

// joinItem is one element of a (possibly implicitly concatenated) string
// literal: either a string piece or a FormattedValue expression.
type joinItem struct {
	piece *strPiece
	expr  ast.Expr
}

// parseStrings parses one or more adjacent string literals (`strings` in the
// grammar: implicit concatenation), including f-strings. It produces a
// Constant for plain str/bytes concatenations and a JoinedStr when any
// f-string is involved, merging adjacent literal text into single Constants
// across segment boundaries exactly as CPython does.
func (p *parser) parseStrings() (ast.Expr, error) {
	start := p.tok().Span.Start
	var items []joinItem
	var bytesVal []byte
	hasF, bytesSeen, strSeen := false, false, false

	for {
		t := p.tok()
		if t.Kind == token.String {
			prefix, body, _ := splitStringLiteral(t.Lit)
			lower := strings.ToLower(prefix)
			raw := strings.Contains(lower, "r")
			if strings.Contains(lower, "b") {
				if strSeen {
					return nil, p.errorf(t.Span.Start, "cannot mix bytes and nonbytes literals")
				}
				bs, err := decodeBytes(body, raw)
				if err != nil {
					return nil, p.errorf(t.Span.Start, "%s", err)
				}
				bytesVal = append(bytesVal, bs...)
				bytesSeen = true
			} else {
				if bytesSeen {
					return nil, p.errorf(t.Span.Start, "cannot mix bytes and nonbytes literals")
				}
				v, err := decodeStr(body, raw)
				if err != nil {
					return nil, p.errorf(t.Span.Start, "%s", err)
				}
				// Constant.kind is "u" only for a lowercase u prefix (CPython
				// leaves it unset for U"...").
				items = append(items, joinItem{piece: &strPiece{
					val: v, span: t.Span, isU: strings.Contains(prefix, "u"),
				}})
				strSeen = true
			}
			p.next()
		} else if t.Kind == token.FStringStart {
			if bytesSeen {
				return nil, p.errorf(t.Span.Start, "cannot mix bytes and nonbytes literals")
			}
			if err := p.parseFStringItems(&items); err != nil {
				return nil, err
			}
			hasF, strSeen = true, true
		} else {
			break
		}
	}

	span := p.spanFrom(start)
	rawText := string(p.src[span.Start.Offset:span.End.Offset])
	if bytesSeen {
		if bytesVal == nil {
			bytesVal = []byte{}
		}
		return &ast.Constant{Base: ast.Base{Span: span}, Value: bytesVal, Raw: rawText}, nil
	}
	if !hasF {
		var sb strings.Builder
		for _, it := range items {
			sb.WriteString(it.piece.val)
		}
		kind := ""
		if items[0].piece.isU {
			kind = "u"
		}
		return &ast.Constant{Base: ast.Base{Span: span}, Value: sb.String(), Raw: rawText, Kind: kind}, nil
	}
	return &ast.JoinedStr{Base: ast.Base{Span: span}, Values: p.mergeJoinItems(items)}, nil
}

// mergeJoinItems merges runs of adjacent string pieces into Constant nodes
// (dropping runs whose combined text is empty, which is why f"" contributes
// nothing) and keeps FormattedValues in place.
func (p *parser) mergeJoinItems(items []joinItem) []ast.Expr {
	var values []ast.Expr
	for i := 0; i < len(items); {
		if items[i].expr != nil {
			values = append(values, items[i].expr)
			i++
			continue
		}
		j := i
		var sb strings.Builder
		for j < len(items) && items[j].piece != nil {
			sb.WriteString(items[j].piece.val)
			j++
		}
		if sb.Len() > 0 {
			span := token.Span{Start: items[i].piece.span.Start, End: items[j-1].piece.span.End}
			kind := ""
			if items[i].piece.isU {
				kind = "u"
			}
			values = append(values, &ast.Constant{
				Base:  ast.Base{Span: span},
				Value: sb.String(),
				Raw:   string(p.src[span.Start.Offset:span.End.Offset]),
				Kind:  kind,
			})
		}
		i = j
	}
	return values
}

// parseFStringItems parses one f-string literal from FSTRING_START through
// FSTRING_END, appending literal-text pieces and FormattedValues to items.
func (p *parser) parseFStringItems(items *[]joinItem) error {
	st := p.next() // FSTRING_START
	prefix, _, _ := splitStringLiteral(st.Lit)
	raw := strings.ContainsAny(prefix, "rR")

	for {
		switch p.kind() {
		case token.FStringMiddle:
			// Adjacent middles (split by {{ and }} escapes) form one piece.
			runStart := p.tok().Span.Start
			var sb strings.Builder
			for p.at(token.FStringMiddle) {
				mt := p.next()
				v, err := decodeStr(mt.Lit, raw)
				if err != nil {
					return p.errorf(mt.Span.Start, "%s", err)
				}
				sb.WriteString(v)
			}
			// The piece extends to the next token ('{' or FSTRING_END): a
			// {{ or }} escape ends its middle token before the skipped
			// brace, but CPython's Constant spans cover it.
			*items = append(*items, joinItem{piece: &strPiece{
				val: sb.String(), span: token.Span{Start: runStart, End: p.tok().Span.Start},
			}})
		case token.LBrace:
			if err := p.parseReplacementField(items, raw); err != nil {
				return err
			}
		case token.FStringEnd:
			p.next()
			return nil
		default:
			return p.unexpected()
		}
	}
}

// parseReplacementField parses one `{...}` replacement field: expression,
// optional `=` debug marker, optional `!conversion`, and optional
// `:format_spec`. The debug marker contributes the self-documenting source
// text as a string piece placed before the FormattedValue.
func (p *parser) parseReplacementField(items *[]joinItem, raw bool) error {
	lbrace := p.next()
	textStart := lbrace.Span.End

	var value ast.Expr
	var err error
	if p.at(token.KwYield) {
		value, err = p.parseYield()
	} else {
		value, err = p.parseStarExpressions()
	}
	if err != nil {
		return err
	}

	var debugPiece *strPiece
	if p.at(token.Eq) {
		p.next()
		// The debug text runs from just after '{' through '=' and any
		// following whitespace, i.e. up to the next token ('}', ':' or '!').
		next := p.tok().Span.Start
		debugPiece = &strPiece{
			val:  p.debugText(textStart, next),
			span: token.Span{Start: textStart, End: next},
		}
	}

	conversion := -1
	if p.at(token.Exclamation) {
		p.next()
		if !p.at(token.Name) {
			return p.errorf(p.tok().Span.Start, "f-string: missing conversion character")
		}
		nt := p.next()
		if nt.Lit != "s" && nt.Lit != "r" && nt.Lit != "a" {
			return p.errorf(nt.Span.Start,
				"f-string: invalid conversion character %q: expected 's', 'r', or 'a'", nt.Lit)
		}
		conversion = int(nt.Lit[0])
	}

	var spec *ast.JoinedStr
	if p.at(token.Colon) {
		if spec, err = p.parseFormatSpec(raw); err != nil {
			return err
		}
	}
	if !p.at(token.RBrace) {
		return p.errorf(p.tok().Span.Start, "f-string: expecting '}'")
	}
	p.next()

	if debugPiece != nil && conversion == -1 && spec == nil {
		conversion = 'r'
	}
	fv := &ast.FormattedValue{
		Base:       ast.Base{Span: token.Span{Start: lbrace.Span.Start, End: p.prevEnd}},
		Value:      value,
		Conversion: conversion,
		FormatSpec: spec,
	}
	if debugPiece != nil {
		*items = append(*items, joinItem{piece: debugPiece})
	}
	*items = append(*items, joinItem{expr: fv})
	return nil
}

// debugText extracts the self-documenting text of a `{expr=}` debug field
// from the source region [start, end): like CPython's tokenizer it drops
// comments (keeping their trailing newline) and normalizes newlines to \n.
// The node span still covers the raw region.
func (p *parser) debugText(start, end token.Position) string {
	b := make([]byte, 0, end.Offset-start.Offset)
	pos := start.Offset
	for _, c := range p.comments {
		if c.Span.End.Offset <= start.Offset {
			continue
		}
		if c.Span.Start.Offset >= end.Offset {
			break
		}
		b = append(b, p.src[pos:c.Span.Start.Offset]...)
		pos = c.Span.End.Offset
	}
	b = append(b, p.src[pos:end.Offset]...)

	out := b[:0]
	for i := 0; i < len(b); i++ {
		if b[i] == '\r' {
			out = append(out, '\n')
			if i+1 < len(b) && b[i+1] == '\n' {
				i++
			}
			continue
		}
		out = append(out, b[i])
	}
	return string(out)
}

// parseFormatSpec parses a `:format_spec` into a JoinedStr spanning from the
// ':' to just before the closing '}'. Adjacent literal runs merge into a
// single Constant exactly as at the f-string top level, so the debug text of
// a nested `{expr=}` field joins the literal text before it; empty runs (the
// zero-width middle the lexer emits before '}') produce no Constant.
func (p *parser) parseFormatSpec(raw bool) (*ast.JoinedStr, error) {
	start := p.next().Span.Start // ':'
	var items []joinItem
	for {
		switch p.kind() {
		case token.FStringMiddle:
			mt := p.next()
			v, err := decodeStr(mt.Lit, raw)
			if err != nil {
				return nil, p.errorf(mt.Span.Start, "%s", err)
			}
			items = append(items, joinItem{piece: &strPiece{val: v, span: mt.Span}})
		case token.LBrace:
			if err := p.parseReplacementField(&items, raw); err != nil {
				return nil, err
			}
		case token.RBrace:
			return &ast.JoinedStr{
				Base:   ast.Base{Span: token.Span{Start: start, End: p.prevEnd}},
				Values: p.mergeJoinItems(items),
			}, nil
		default:
			return nil, p.unexpected()
		}
	}
}
