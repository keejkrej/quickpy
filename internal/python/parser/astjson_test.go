package parser

// JSON serialization of ASTs matching tools/golden/gen_ast.py, used by the
// golden tests to compare against CPython's ast output field-for-field.

import (
	"encoding/binary"
	"encoding/hex"
	"math"
	"math/big"
	"strconv"
	"unicode/utf8"

	"github.com/keejkrej/quickpy/internal/python/ast"
)

func nodeJSON(typ string, b ast.Base, withPos bool) map[string]any {
	m := map[string]any{"_type": typ}
	if withPos {
		m["lineno"] = b.Span.Start.Line
		m["col_offset"] = b.Span.Start.Col
		m["end_lineno"] = b.Span.End.Line
		m["end_col_offset"] = b.Span.End.Col
	}
	return m
}

func exprsJSON(es []ast.Expr) []any {
	out := make([]any, 0, len(es))
	for _, e := range es {
		out = append(out, exprJSON(e))
	}
	return out
}

func exprJSON(e ast.Expr) any {
	if e == nil {
		return nil
	}
	switch n := e.(type) {
	case *ast.BoolOp:
		m := nodeJSON("BoolOp", n.Base, true)
		m["op"] = n.Op.String()
		m["values"] = exprsJSON(n.Values)
		return m
	case *ast.NamedExpr:
		m := nodeJSON("NamedExpr", n.Base, true)
		m["target"] = exprJSON(n.Target)
		m["value"] = exprJSON(n.Value)
		return m
	case *ast.BinOp:
		m := nodeJSON("BinOp", n.Base, true)
		m["left"] = exprJSON(n.Left)
		m["op"] = n.Op.String()
		m["right"] = exprJSON(n.Right)
		return m
	case *ast.UnaryOp:
		m := nodeJSON("UnaryOp", n.Base, true)
		m["op"] = n.Op.String()
		m["operand"] = exprJSON(n.Operand)
		return m
	case *ast.Lambda:
		m := nodeJSON("Lambda", n.Base, true)
		m["args"] = argumentsJSON(n.Args)
		m["body"] = exprJSON(n.Body)
		return m
	case *ast.IfExp:
		m := nodeJSON("IfExp", n.Base, true)
		m["test"] = exprJSON(n.Test)
		m["body"] = exprJSON(n.Body)
		m["orelse"] = exprJSON(n.OrElse)
		return m
	case *ast.Dict:
		m := nodeJSON("Dict", n.Base, true)
		m["keys"] = exprsJSON(n.Keys)
		m["values"] = exprsJSON(n.Values)
		return m
	case *ast.Set:
		m := nodeJSON("Set", n.Base, true)
		m["elts"] = exprsJSON(n.Elts)
		return m
	case *ast.ListComp:
		m := nodeJSON("ListComp", n.Base, true)
		m["elt"] = exprJSON(n.Elt)
		m["generators"] = comprehensionsJSON(n.Generators)
		return m
	case *ast.SetComp:
		m := nodeJSON("SetComp", n.Base, true)
		m["elt"] = exprJSON(n.Elt)
		m["generators"] = comprehensionsJSON(n.Generators)
		return m
	case *ast.DictComp:
		m := nodeJSON("DictComp", n.Base, true)
		m["key"] = exprJSON(n.Key)
		m["value"] = exprJSON(n.Value)
		m["generators"] = comprehensionsJSON(n.Generators)
		return m
	case *ast.GeneratorExp:
		m := nodeJSON("GeneratorExp", n.Base, true)
		m["elt"] = exprJSON(n.Elt)
		m["generators"] = comprehensionsJSON(n.Generators)
		return m
	case *ast.Await:
		m := nodeJSON("Await", n.Base, true)
		m["value"] = exprJSON(n.Value)
		return m
	case *ast.Yield:
		m := nodeJSON("Yield", n.Base, true)
		m["value"] = exprJSON(n.Value)
		return m
	case *ast.YieldFrom:
		m := nodeJSON("YieldFrom", n.Base, true)
		m["value"] = exprJSON(n.Value)
		return m
	case *ast.Compare:
		m := nodeJSON("Compare", n.Base, true)
		m["left"] = exprJSON(n.Left)
		ops := make([]any, 0, len(n.Ops))
		for _, op := range n.Ops {
			ops = append(ops, op.String())
		}
		m["ops"] = ops
		m["comparators"] = exprsJSON(n.Comparators)
		return m
	case *ast.Call:
		m := nodeJSON("Call", n.Base, true)
		m["func"] = exprJSON(n.Func)
		m["args"] = exprsJSON(n.Args)
		kws := make([]any, 0, len(n.Keywords))
		for _, kw := range n.Keywords {
			kws = append(kws, keywordJSON(kw))
		}
		m["keywords"] = kws
		return m
	case *ast.FormattedValue:
		m := nodeJSON("FormattedValue", n.Base, true)
		m["value"] = exprJSON(n.Value)
		m["conversion"] = n.Conversion
		if n.FormatSpec != nil {
			m["format_spec"] = exprJSON(n.FormatSpec)
		} else {
			m["format_spec"] = nil
		}
		return m
	case *ast.JoinedStr:
		m := nodeJSON("JoinedStr", n.Base, true)
		m["values"] = exprsJSON(n.Values)
		return m
	case *ast.Constant:
		m := nodeJSON("Constant", n.Base, true)
		m["value"] = constJSON(n.Value)
		if n.Kind != "" {
			m["kind"] = n.Kind
		} else {
			m["kind"] = nil
		}
		return m
	case *ast.Attribute:
		m := nodeJSON("Attribute", n.Base, true)
		m["value"] = exprJSON(n.Value)
		m["attr"] = n.Attr
		m["ctx"] = n.Ctx.String()
		return m
	case *ast.Subscript:
		m := nodeJSON("Subscript", n.Base, true)
		m["value"] = exprJSON(n.Value)
		m["slice"] = exprJSON(n.Slice)
		m["ctx"] = n.Ctx.String()
		return m
	case *ast.Starred:
		m := nodeJSON("Starred", n.Base, true)
		m["value"] = exprJSON(n.Value)
		m["ctx"] = n.Ctx.String()
		return m
	case *ast.Name:
		m := nodeJSON("Name", n.Base, true)
		m["id"] = n.Id
		m["ctx"] = n.Ctx.String()
		return m
	case *ast.List:
		m := nodeJSON("List", n.Base, true)
		m["elts"] = exprsJSON(n.Elts)
		m["ctx"] = n.Ctx.String()
		return m
	case *ast.Tuple:
		m := nodeJSON("Tuple", n.Base, true)
		m["elts"] = exprsJSON(n.Elts)
		m["ctx"] = n.Ctx.String()
		return m
	case *ast.Slice:
		m := nodeJSON("Slice", n.Base, true)
		m["lower"] = exprJSON(n.Lower)
		m["upper"] = exprJSON(n.Upper)
		m["step"] = exprJSON(n.Step)
		return m
	}
	panic("exprJSON: unhandled node")
}

func moduleJSON(m *ast.Module) any {
	d := map[string]any{"_type": "Module"}
	d["body"] = stmtsJSON(m.Body)
	d["type_ignores"] = []any{}
	return d
}

func stmtsJSON(ss []ast.Stmt) []any {
	out := make([]any, 0, len(ss))
	for _, s := range ss {
		out = append(out, stmtJSON(s))
	}
	return out
}

func identJSON(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func namesJSON(names []string) []any {
	out := make([]any, 0, len(names))
	for _, n := range names {
		out = append(out, n)
	}
	return out
}

func stmtJSON(s ast.Stmt) any {
	switch n := s.(type) {
	case *ast.FunctionDef:
		return functionDefJSON("FunctionDef", n.Base, n.Name, n.Args, n.Body, n.DecoratorList, n.Returns, n.TypeParams)
	case *ast.AsyncFunctionDef:
		return functionDefJSON("AsyncFunctionDef", n.Base, n.Name, n.Args, n.Body, n.DecoratorList, n.Returns, n.TypeParams)
	case *ast.ClassDef:
		m := nodeJSON("ClassDef", n.Base, true)
		m["name"] = n.Name
		m["bases"] = exprsJSON(n.Bases)
		kws := make([]any, 0, len(n.Keywords))
		for _, kw := range n.Keywords {
			kws = append(kws, keywordJSON(kw))
		}
		m["keywords"] = kws
		m["body"] = stmtsJSON(n.Body)
		m["decorator_list"] = exprsJSON(n.DecoratorList)
		m["type_params"] = typeParamsJSON(n.TypeParams)
		return m
	case *ast.Return:
		m := nodeJSON("Return", n.Base, true)
		m["value"] = exprJSON(n.Value)
		return m
	case *ast.Delete:
		m := nodeJSON("Delete", n.Base, true)
		m["targets"] = exprsJSON(n.Targets)
		return m
	case *ast.Assign:
		m := nodeJSON("Assign", n.Base, true)
		m["targets"] = exprsJSON(n.Targets)
		m["value"] = exprJSON(n.Value)
		return m
	case *ast.TypeAlias:
		m := nodeJSON("TypeAlias", n.Base, true)
		m["name"] = exprJSON(n.Name)
		m["type_params"] = typeParamsJSON(n.TypeParams)
		m["value"] = exprJSON(n.Value)
		return m
	case *ast.AugAssign:
		m := nodeJSON("AugAssign", n.Base, true)
		m["target"] = exprJSON(n.Target)
		m["op"] = n.Op.String()
		m["value"] = exprJSON(n.Value)
		return m
	case *ast.AnnAssign:
		m := nodeJSON("AnnAssign", n.Base, true)
		m["target"] = exprJSON(n.Target)
		m["annotation"] = exprJSON(n.Annotation)
		m["value"] = exprJSON(n.Value)
		simple := 0
		if n.Simple {
			simple = 1
		}
		m["simple"] = simple
		return m
	case *ast.For:
		return forJSON("For", n.Base, n.Target, n.Iter, n.Body, n.OrElse)
	case *ast.AsyncFor:
		return forJSON("AsyncFor", n.Base, n.Target, n.Iter, n.Body, n.OrElse)
	case *ast.While:
		m := nodeJSON("While", n.Base, true)
		m["test"] = exprJSON(n.Test)
		m["body"] = stmtsJSON(n.Body)
		m["orelse"] = stmtsJSON(n.OrElse)
		return m
	case *ast.If:
		m := nodeJSON("If", n.Base, true)
		m["test"] = exprJSON(n.Test)
		m["body"] = stmtsJSON(n.Body)
		m["orelse"] = stmtsJSON(n.OrElse)
		return m
	case *ast.With:
		return withJSON("With", n.Base, n.Items, n.Body)
	case *ast.AsyncWith:
		return withJSON("AsyncWith", n.Base, n.Items, n.Body)
	case *ast.Match:
		m := nodeJSON("Match", n.Base, true)
		m["subject"] = exprJSON(n.Subject)
		cases := make([]any, 0, len(n.Cases))
		for _, c := range n.Cases {
			cases = append(cases, matchCaseJSON(c))
		}
		m["cases"] = cases
		return m
	case *ast.Raise:
		m := nodeJSON("Raise", n.Base, true)
		m["exc"] = exprJSON(n.Exc)
		m["cause"] = exprJSON(n.Cause)
		return m
	case *ast.Try:
		return tryJSON("Try", n.Base, n.Body, n.Handlers, n.OrElse, n.FinalBody)
	case *ast.TryStar:
		return tryJSON("TryStar", n.Base, n.Body, n.Handlers, n.OrElse, n.FinalBody)
	case *ast.Assert:
		m := nodeJSON("Assert", n.Base, true)
		m["test"] = exprJSON(n.Test)
		m["msg"] = exprJSON(n.Msg)
		return m
	case *ast.Import:
		m := nodeJSON("Import", n.Base, true)
		m["names"] = aliasesJSON(n.Names)
		return m
	case *ast.ImportFrom:
		m := nodeJSON("ImportFrom", n.Base, true)
		m["module"] = identJSON(n.Module)
		m["names"] = aliasesJSON(n.Names)
		m["level"] = n.Level
		return m
	case *ast.Global:
		m := nodeJSON("Global", n.Base, true)
		m["names"] = namesJSON(n.Names)
		return m
	case *ast.Nonlocal:
		m := nodeJSON("Nonlocal", n.Base, true)
		m["names"] = namesJSON(n.Names)
		return m
	case *ast.ExprStmt:
		m := nodeJSON("Expr", n.Base, true)
		m["value"] = exprJSON(n.Value)
		return m
	case *ast.Pass:
		return nodeJSON("Pass", n.Base, true)
	case *ast.Break:
		return nodeJSON("Break", n.Base, true)
	case *ast.Continue:
		return nodeJSON("Continue", n.Base, true)
	}
	panic("stmtJSON: unhandled node")
}

func functionDefJSON(typ string, b ast.Base, name string, args *ast.Arguments,
	body []ast.Stmt, decorators []ast.Expr, returns ast.Expr, tps []ast.TypeParam) any {
	m := nodeJSON(typ, b, true)
	m["name"] = name
	m["args"] = argumentsJSON(args)
	m["body"] = stmtsJSON(body)
	m["decorator_list"] = exprsJSON(decorators)
	m["returns"] = exprJSON(returns)
	m["type_params"] = typeParamsJSON(tps)
	return m
}

func forJSON(typ string, b ast.Base, target, iter ast.Expr, body, orelse []ast.Stmt) any {
	m := nodeJSON(typ, b, true)
	m["target"] = exprJSON(target)
	m["iter"] = exprJSON(iter)
	m["body"] = stmtsJSON(body)
	m["orelse"] = stmtsJSON(orelse)
	return m
}

func withJSON(typ string, b ast.Base, items []*ast.WithItem, body []ast.Stmt) any {
	m := nodeJSON(typ, b, true)
	its := make([]any, 0, len(items))
	for _, it := range items {
		d := nodeJSON("withitem", it.Base, false)
		d["context_expr"] = exprJSON(it.ContextExpr)
		d["optional_vars"] = exprJSON(it.OptionalVars)
		its = append(its, d)
	}
	m["items"] = its
	m["body"] = stmtsJSON(body)
	return m
}

func tryJSON(typ string, b ast.Base, body []ast.Stmt, handlers []*ast.ExceptHandler, orelse, finalBody []ast.Stmt) any {
	m := nodeJSON(typ, b, true)
	m["body"] = stmtsJSON(body)
	hs := make([]any, 0, len(handlers))
	for _, h := range handlers {
		d := nodeJSON("ExceptHandler", h.Base, true)
		d["type"] = exprJSON(h.Type)
		d["name"] = identJSON(h.Name)
		d["body"] = stmtsJSON(h.Body)
		hs = append(hs, d)
	}
	m["handlers"] = hs
	m["orelse"] = stmtsJSON(orelse)
	m["finalbody"] = stmtsJSON(finalBody)
	return m
}

func aliasesJSON(names []*ast.Alias) []any {
	out := make([]any, 0, len(names))
	for _, a := range names {
		d := nodeJSON("alias", a.Base, true)
		d["name"] = a.Name
		d["asname"] = identJSON(a.AsName)
		out = append(out, d)
	}
	return out
}

func matchCaseJSON(c *ast.MatchCase) any {
	d := nodeJSON("match_case", c.Base, false)
	d["pattern"] = patternJSON(c.Pattern)
	d["guard"] = exprJSON(c.Guard)
	d["body"] = stmtsJSON(c.Body)
	return d
}

func patternsJSON(pats []ast.Pattern) []any {
	out := make([]any, 0, len(pats))
	for _, pat := range pats {
		out = append(out, patternJSON(pat))
	}
	return out
}

func patternJSON(pat ast.Pattern) any {
	if pat == nil {
		return nil
	}
	switch n := pat.(type) {
	case *ast.MatchValue:
		m := nodeJSON("MatchValue", n.Base, true)
		m["value"] = exprJSON(n.Value)
		return m
	case *ast.MatchSingleton:
		m := nodeJSON("MatchSingleton", n.Base, true)
		m["value"] = n.Value
		return m
	case *ast.MatchSequence:
		m := nodeJSON("MatchSequence", n.Base, true)
		m["patterns"] = patternsJSON(n.Patterns)
		return m
	case *ast.MatchMapping:
		m := nodeJSON("MatchMapping", n.Base, true)
		m["keys"] = exprsJSON(n.Keys)
		m["patterns"] = patternsJSON(n.Patterns)
		m["rest"] = identJSON(n.Rest)
		return m
	case *ast.MatchClass:
		m := nodeJSON("MatchClass", n.Base, true)
		m["cls"] = exprJSON(n.Cls)
		m["patterns"] = patternsJSON(n.Patterns)
		m["kwd_attrs"] = namesJSON(n.KwdAttrs)
		m["kwd_patterns"] = patternsJSON(n.KwdPatterns)
		return m
	case *ast.MatchStar:
		m := nodeJSON("MatchStar", n.Base, true)
		m["name"] = identJSON(n.Name)
		return m
	case *ast.MatchAs:
		m := nodeJSON("MatchAs", n.Base, true)
		m["pattern"] = patternJSON(n.Pattern)
		m["name"] = identJSON(n.Name)
		return m
	case *ast.MatchOr:
		m := nodeJSON("MatchOr", n.Base, true)
		m["patterns"] = patternsJSON(n.Patterns)
		return m
	}
	panic("patternJSON: unhandled node")
}

func typeParamsJSON(tps []ast.TypeParam) []any {
	out := make([]any, 0, len(tps))
	for _, tp := range tps {
		switch n := tp.(type) {
		case *ast.TypeVar:
			m := nodeJSON("TypeVar", n.Base, true)
			m["name"] = n.Name
			m["bound"] = exprJSON(n.Bound)
			m["default_value"] = exprJSON(n.DefaultValue)
			out = append(out, m)
		case *ast.ParamSpec:
			m := nodeJSON("ParamSpec", n.Base, true)
			m["name"] = n.Name
			m["default_value"] = exprJSON(n.DefaultValue)
			out = append(out, m)
		case *ast.TypeVarTuple:
			m := nodeJSON("TypeVarTuple", n.Base, true)
			m["name"] = n.Name
			m["default_value"] = exprJSON(n.DefaultValue)
			out = append(out, m)
		default:
			panic("typeParamsJSON: unhandled node")
		}
	}
	return out
}

func comprehensionsJSON(gens []*ast.Comprehension) []any {
	out := make([]any, 0, len(gens))
	for _, g := range gens {
		m := nodeJSON("comprehension", g.Base, false)
		m["target"] = exprJSON(g.Target)
		m["iter"] = exprJSON(g.Iter)
		m["ifs"] = exprsJSON(g.Ifs)
		isAsync := 0
		if g.IsAsync {
			isAsync = 1
		}
		m["is_async"] = isAsync
		out = append(out, m)
	}
	return out
}

func keywordJSON(kw *ast.Keyword) any {
	m := nodeJSON("keyword", kw.Base, true)
	if kw.Arg != "" {
		m["arg"] = kw.Arg
	} else {
		m["arg"] = nil
	}
	m["value"] = exprJSON(kw.Value)
	return m
}

func argJSON(a *ast.Arg) any {
	if a == nil {
		return nil
	}
	m := nodeJSON("arg", a.Base, true)
	m["arg"] = a.Arg
	m["annotation"] = exprJSON(a.Annotation)
	return m
}

func argsJSON(as []*ast.Arg) []any {
	out := make([]any, 0, len(as))
	for _, a := range as {
		out = append(out, argJSON(a))
	}
	return out
}

func argumentsJSON(a *ast.Arguments) any {
	m := nodeJSON("arguments", a.Base, false)
	m["posonlyargs"] = argsJSON(a.PosOnlyArgs)
	m["args"] = argsJSON(a.Args)
	m["vararg"] = argJSON(a.VarArg)
	m["kwonlyargs"] = argsJSON(a.KwOnlyArgs)
	m["kw_defaults"] = exprsJSON(a.KwDefaults)
	m["kwarg"] = argJSON(a.KwArg)
	m["defaults"] = exprsJSON(a.Defaults)
	return m
}

func floatHex(f float64) string {
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], math.Float64bits(f))
	return hex.EncodeToString(b[:])
}

func constJSON(v any) any {
	switch x := v.(type) {
	case nil:
		return map[string]any{"t": "None"}
	case ast.EllipsisValue:
		return map[string]any{"t": "Ellipsis"}
	case bool:
		return map[string]any{"t": "bool", "v": x}
	case int64:
		return map[string]any{"t": "int", "v": strconv.FormatInt(x, 10)}
	case *big.Int:
		return map[string]any{"t": "int", "v": x.String()}
	case float64:
		return map[string]any{"t": "float", "v": floatHex(x)}
	case complex128:
		return map[string]any{"t": "complex", "re": floatHex(real(x)), "im": floatHex(imag(x))}
	case string:
		if utf8.ValidString(x) {
			return map[string]any{"t": "str", "v": x}
		}
		return map[string]any{"t": "str_hex", "v": hex.EncodeToString([]byte(x))}
	case []byte:
		return map[string]any{"t": "bytes", "v": hex.EncodeToString(x)}
	}
	panic("constJSON: unhandled value type")
}
