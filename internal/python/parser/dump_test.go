package parser

// Compact, deterministic AST rendering for handwritten table-driven tests.
// Spans are omitted; dedicated tests cover positions.

import (
	"fmt"
	"math/big"
	"strconv"
	"strings"

	"github.com/keejkrej/quickpy/internal/python/ast"
)

func ctxSuffix(c ast.ExprContext) string {
	switch c {
	case ast.Store:
		return "@S"
	case ast.Del:
		return "@D"
	}
	return ""
}

func dumpExprs(es []ast.Expr) string {
	parts := make([]string, len(es))
	for i, e := range es {
		parts[i] = dumpExpr(e)
	}
	return strings.Join(parts, ", ")
}

func constRepr(v any) string {
	switch x := v.(type) {
	case nil:
		return "None"
	case bool:
		if x {
			return "True"
		}
		return "False"
	case int64:
		return strconv.FormatInt(x, 10)
	case *big.Int:
		return x.String()
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64)
	case complex128:
		return strconv.FormatFloat(imag(x), 'g', -1, 64) + "j"
	case string:
		return strconv.Quote(x)
	case []byte:
		return "b" + strconv.Quote(string(x))
	case ast.EllipsisValue:
		return "..."
	}
	return fmt.Sprintf("?%T", v)
}

func dumpComprehensions(gens []*ast.Comprehension) string {
	var sb strings.Builder
	for _, g := range gens {
		sb.WriteString(", ")
		if g.IsAsync {
			sb.WriteString("async ")
		}
		fmt.Fprintf(&sb, "for %s in %s", dumpExpr(g.Target), dumpExpr(g.Iter))
		for _, c := range g.Ifs {
			fmt.Fprintf(&sb, " if %s", dumpExpr(c))
		}
	}
	return sb.String()
}

func dumpParams(a *ast.Arguments) string {
	var parts []string
	total := len(a.PosOnlyArgs) + len(a.Args)
	firstDefault := total - len(a.Defaults)
	idx := 0
	renderArg := func(x *ast.Arg) string {
		s := x.Arg
		if idx >= firstDefault {
			s += "=" + dumpExpr(a.Defaults[idx-firstDefault])
		}
		idx++
		return s
	}
	for _, x := range a.PosOnlyArgs {
		parts = append(parts, renderArg(x))
	}
	if len(a.PosOnlyArgs) > 0 {
		parts = append(parts, "/")
	}
	for _, x := range a.Args {
		parts = append(parts, renderArg(x))
	}
	switch {
	case a.VarArg != nil:
		parts = append(parts, "*"+a.VarArg.Arg)
	case len(a.KwOnlyArgs) > 0:
		parts = append(parts, "*")
	}
	for i, x := range a.KwOnlyArgs {
		s := x.Arg
		if a.KwDefaults[i] != nil {
			s += "=" + dumpExpr(a.KwDefaults[i])
		}
		parts = append(parts, s)
	}
	if a.KwArg != nil {
		parts = append(parts, "**"+a.KwArg.Arg)
	}
	return strings.Join(parts, ", ")
}

func dumpExpr(e ast.Expr) string {
	if e == nil {
		return ""
	}
	switch n := e.(type) {
	case *ast.Name:
		return n.Id + ctxSuffix(n.Ctx)
	case *ast.Constant:
		return constRepr(n.Value)
	case *ast.BoolOp:
		return fmt.Sprintf("%s(%s)", n.Op, dumpExprs(n.Values))
	case *ast.BinOp:
		return fmt.Sprintf("%s(%s, %s)", n.Op, dumpExpr(n.Left), dumpExpr(n.Right))
	case *ast.UnaryOp:
		return fmt.Sprintf("%s(%s)", n.Op, dumpExpr(n.Operand))
	case *ast.Compare:
		var sb strings.Builder
		sb.WriteString("Compare(" + dumpExpr(n.Left))
		for i, op := range n.Ops {
			fmt.Fprintf(&sb, " %s %s", op, dumpExpr(n.Comparators[i]))
		}
		return sb.String() + ")"
	case *ast.NamedExpr:
		return fmt.Sprintf("NamedExpr(%s, %s)", dumpExpr(n.Target), dumpExpr(n.Value))
	case *ast.IfExp:
		return fmt.Sprintf("IfExp(%s, %s, %s)", dumpExpr(n.Test), dumpExpr(n.Body), dumpExpr(n.OrElse))
	case *ast.Lambda:
		return fmt.Sprintf("Lambda([%s], %s)", dumpParams(n.Args), dumpExpr(n.Body))
	case *ast.Call:
		var parts []string
		if len(n.Args) > 0 {
			parts = append(parts, dumpExprs(n.Args))
		}
		for _, kw := range n.Keywords {
			if kw.Arg == "" {
				parts = append(parts, "**"+dumpExpr(kw.Value))
			} else {
				parts = append(parts, kw.Arg+"="+dumpExpr(kw.Value))
			}
		}
		return fmt.Sprintf("Call(%s; %s)", dumpExpr(n.Func), strings.Join(parts, ", "))
	case *ast.Attribute:
		return fmt.Sprintf("Attr(%s, %s)%s", dumpExpr(n.Value), n.Attr, ctxSuffix(n.Ctx))
	case *ast.Subscript:
		return fmt.Sprintf("Sub(%s, %s)%s", dumpExpr(n.Value), dumpExpr(n.Slice), ctxSuffix(n.Ctx))
	case *ast.Slice:
		return fmt.Sprintf("Slice(%s:%s:%s)", dumpExpr(n.Lower), dumpExpr(n.Upper), dumpExpr(n.Step))
	case *ast.Starred:
		return fmt.Sprintf("Star(%s)%s", dumpExpr(n.Value), ctxSuffix(n.Ctx))
	case *ast.Tuple:
		return fmt.Sprintf("Tuple(%s)%s", dumpExprs(n.Elts), ctxSuffix(n.Ctx))
	case *ast.List:
		return fmt.Sprintf("List(%s)%s", dumpExprs(n.Elts), ctxSuffix(n.Ctx))
	case *ast.Set:
		return fmt.Sprintf("Set(%s)", dumpExprs(n.Elts))
	case *ast.Dict:
		var parts []string
		for i, k := range n.Keys {
			if k == nil {
				parts = append(parts, "**"+dumpExpr(n.Values[i]))
			} else {
				parts = append(parts, dumpExpr(k)+": "+dumpExpr(n.Values[i]))
			}
		}
		return fmt.Sprintf("Dict(%s)", strings.Join(parts, ", "))
	case *ast.ListComp:
		return fmt.Sprintf("ListComp(%s%s)", dumpExpr(n.Elt), dumpComprehensions(n.Generators))
	case *ast.SetComp:
		return fmt.Sprintf("SetComp(%s%s)", dumpExpr(n.Elt), dumpComprehensions(n.Generators))
	case *ast.DictComp:
		return fmt.Sprintf("DictComp(%s: %s%s)", dumpExpr(n.Key), dumpExpr(n.Value),
			dumpComprehensions(n.Generators))
	case *ast.GeneratorExp:
		return fmt.Sprintf("GenExp(%s%s)", dumpExpr(n.Elt), dumpComprehensions(n.Generators))
	case *ast.Await:
		return fmt.Sprintf("Await(%s)", dumpExpr(n.Value))
	case *ast.Yield:
		if n.Value == nil {
			return "Yield()"
		}
		return fmt.Sprintf("Yield(%s)", dumpExpr(n.Value))
	case *ast.YieldFrom:
		return fmt.Sprintf("YieldFrom(%s)", dumpExpr(n.Value))
	case *ast.FormattedValue:
		s := "FV(" + dumpExpr(n.Value)
		if n.Conversion != -1 {
			s += fmt.Sprintf(", !%c", rune(n.Conversion))
		}
		if n.FormatSpec != nil {
			s += ", spec=" + dumpExpr(n.FormatSpec)
		}
		return s + ")"
	case *ast.JoinedStr:
		return fmt.Sprintf("Join(%s)", dumpExprs(n.Values))
	}
	return fmt.Sprintf("?%T", e)
}

func dumpStmts(ss []ast.Stmt) string {
	parts := make([]string, len(ss))
	for i, s := range ss {
		parts[i] = dumpStmt(s)
	}
	return strings.Join(parts, "; ")
}

func dumpBlock(ss []ast.Stmt) string {
	return "[" + dumpStmts(ss) + "]"
}

func dumpOrElse(ss []ast.Stmt) string {
	if len(ss) == 0 {
		return ""
	}
	return " else " + dumpBlock(ss)
}

func dumpDecorators(ds []ast.Expr) string {
	var sb strings.Builder
	for _, d := range ds {
		sb.WriteString("@" + dumpExpr(d) + " ")
	}
	return sb.String()
}

func dumpTypeParams(tps []ast.TypeParam) string {
	if len(tps) == 0 {
		return ""
	}
	parts := make([]string, len(tps))
	for i, tp := range tps {
		switch x := tp.(type) {
		case *ast.TypeVar:
			s := x.Name
			if x.Bound != nil {
				s += ": " + dumpExpr(x.Bound)
			}
			if x.DefaultValue != nil {
				s += " = " + dumpExpr(x.DefaultValue)
			}
			parts[i] = s
		case *ast.ParamSpec:
			s := "**" + x.Name
			if x.DefaultValue != nil {
				s += " = " + dumpExpr(x.DefaultValue)
			}
			parts[i] = s
		case *ast.TypeVarTuple:
			s := "*" + x.Name
			if x.DefaultValue != nil {
				s += " = " + dumpExpr(x.DefaultValue)
			}
			parts[i] = s
		}
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

func dumpAliases(names []*ast.Alias) string {
	parts := make([]string, len(names))
	for i, a := range names {
		parts[i] = a.Name
		if a.AsName != "" {
			parts[i] += " as " + a.AsName
		}
	}
	return strings.Join(parts, ", ")
}

func dumpStmt(s ast.Stmt) string {
	switch n := s.(type) {
	case *ast.Pass:
		return "Pass"
	case *ast.Break:
		return "Break"
	case *ast.Continue:
		return "Continue"
	case *ast.ExprStmt:
		return "Expr(" + dumpExpr(n.Value) + ")"
	case *ast.Assign:
		return fmt.Sprintf("Assign(%s = %s)", dumpExprs(n.Targets), dumpExpr(n.Value))
	case *ast.AugAssign:
		return fmt.Sprintf("AugAssign(%s %s= %s)", dumpExpr(n.Target), n.Op, dumpExpr(n.Value))
	case *ast.AnnAssign:
		s := fmt.Sprintf("AnnAssign(%s: %s", dumpExpr(n.Target), dumpExpr(n.Annotation))
		if n.Value != nil {
			s += " = " + dumpExpr(n.Value)
		}
		if n.Simple {
			s += ", simple"
		}
		return s + ")"
	case *ast.Return:
		if n.Value == nil {
			return "Return()"
		}
		return "Return(" + dumpExpr(n.Value) + ")"
	case *ast.Delete:
		return "Del(" + dumpExprs(n.Targets) + ")"
	case *ast.Global:
		return "Global(" + strings.Join(n.Names, ", ") + ")"
	case *ast.Nonlocal:
		return "Nonlocal(" + strings.Join(n.Names, ", ") + ")"
	case *ast.Assert:
		if n.Msg == nil {
			return "Assert(" + dumpExpr(n.Test) + ")"
		}
		return fmt.Sprintf("Assert(%s, %s)", dumpExpr(n.Test), dumpExpr(n.Msg))
	case *ast.Raise:
		switch {
		case n.Exc == nil:
			return "Raise()"
		case n.Cause == nil:
			return "Raise(" + dumpExpr(n.Exc) + ")"
		default:
			return fmt.Sprintf("Raise(%s from %s)", dumpExpr(n.Exc), dumpExpr(n.Cause))
		}
	case *ast.Import:
		return "Import(" + dumpAliases(n.Names) + ")"
	case *ast.ImportFrom:
		return fmt.Sprintf("From(%d:%s; %s)", n.Level, n.Module, dumpAliases(n.Names))
	case *ast.TypeAlias:
		return fmt.Sprintf("TypeAlias(%s%s = %s)", dumpExpr(n.Name), dumpTypeParams(n.TypeParams), dumpExpr(n.Value))
	case *ast.If:
		return fmt.Sprintf("If(%s, %s%s)", dumpExpr(n.Test), dumpBlock(n.Body), dumpOrElse(n.OrElse))
	case *ast.While:
		return fmt.Sprintf("While(%s, %s%s)", dumpExpr(n.Test), dumpBlock(n.Body), dumpOrElse(n.OrElse))
	case *ast.For:
		return fmt.Sprintf("For(%s in %s, %s%s)", dumpExpr(n.Target), dumpExpr(n.Iter), dumpBlock(n.Body), dumpOrElse(n.OrElse))
	case *ast.AsyncFor:
		return fmt.Sprintf("AsyncFor(%s in %s, %s%s)", dumpExpr(n.Target), dumpExpr(n.Iter), dumpBlock(n.Body), dumpOrElse(n.OrElse))
	case *ast.With:
		return fmt.Sprintf("With(%s, %s)", dumpWithItems(n.Items), dumpBlock(n.Body))
	case *ast.AsyncWith:
		return fmt.Sprintf("AsyncWith(%s, %s)", dumpWithItems(n.Items), dumpBlock(n.Body))
	case *ast.Try:
		return dumpTry("Try", n.Body, n.Handlers, n.OrElse, n.FinalBody)
	case *ast.TryStar:
		return dumpTry("TryStar", n.Body, n.Handlers, n.OrElse, n.FinalBody)
	case *ast.FunctionDef:
		return dumpFuncDef("Def", n.Name, n.Args, n.Returns, n.Body, n.DecoratorList, n.TypeParams)
	case *ast.AsyncFunctionDef:
		return dumpFuncDef("AsyncDef", n.Name, n.Args, n.Returns, n.Body, n.DecoratorList, n.TypeParams)
	case *ast.ClassDef:
		var args []string
		if len(n.Bases) > 0 {
			args = append(args, dumpExprs(n.Bases))
		}
		for _, kw := range n.Keywords {
			if kw.Arg == "" {
				args = append(args, "**"+dumpExpr(kw.Value))
			} else {
				args = append(args, kw.Arg+"="+dumpExpr(kw.Value))
			}
		}
		return fmt.Sprintf("%sClass(%s%s(%s), %s)", dumpDecorators(n.DecoratorList), n.Name,
			dumpTypeParams(n.TypeParams), strings.Join(args, ", "), dumpBlock(n.Body))
	case *ast.Match:
		var sb strings.Builder
		fmt.Fprintf(&sb, "Match(%s", dumpExpr(n.Subject))
		for _, c := range n.Cases {
			sb.WriteString(", case " + dumpPattern(c.Pattern))
			if c.Guard != nil {
				sb.WriteString(" if " + dumpExpr(c.Guard))
			}
			sb.WriteString(" => " + dumpBlock(c.Body))
		}
		return sb.String() + ")"
	}
	return fmt.Sprintf("?%T", s)
}

func dumpWithItems(items []*ast.WithItem) string {
	parts := make([]string, len(items))
	for i, it := range items {
		parts[i] = dumpExpr(it.ContextExpr)
		if it.OptionalVars != nil {
			parts[i] += " as " + dumpExpr(it.OptionalVars)
		}
	}
	return strings.Join(parts, ", ")
}

func dumpTry(kind string, body []ast.Stmt, handlers []*ast.ExceptHandler, orelse, final []ast.Stmt) string {
	var sb strings.Builder
	sb.WriteString(kind + "(" + dumpBlock(body))
	for _, h := range handlers {
		sb.WriteString(", except")
		if h.Type != nil {
			sb.WriteString(" " + dumpExpr(h.Type))
		}
		if h.Name != "" {
			sb.WriteString(" as " + h.Name)
		}
		sb.WriteString(" " + dumpBlock(h.Body))
	}
	sb.WriteString(dumpOrElse(orelse))
	if len(final) > 0 {
		sb.WriteString(" finally " + dumpBlock(final))
	}
	return sb.String() + ")"
}

func dumpFuncDef(kind, name string, args *ast.Arguments, returns ast.Expr,
	body []ast.Stmt, decorators []ast.Expr, tps []ast.TypeParam) string {
	s := fmt.Sprintf("%s%s(%s%s[%s]", dumpDecorators(decorators), kind, name, dumpTypeParams(tps), dumpFuncParams(args))
	if returns != nil {
		s += " -> " + dumpExpr(returns)
	}
	return s + ", " + dumpBlock(body) + ")"
}

// dumpFuncParams renders def parameters like dumpParams, plus annotations.
func dumpFuncParams(a *ast.Arguments) string {
	base := dumpParams(a)
	var anns []string
	each := func(x *ast.Arg) {
		if x != nil && x.Annotation != nil {
			anns = append(anns, x.Arg+": "+dumpExpr(x.Annotation))
		}
	}
	for _, x := range a.PosOnlyArgs {
		each(x)
	}
	for _, x := range a.Args {
		each(x)
	}
	each(a.VarArg)
	for _, x := range a.KwOnlyArgs {
		each(x)
	}
	each(a.KwArg)
	if len(anns) == 0 {
		return base
	}
	return base + " ann{" + strings.Join(anns, ", ") + "}"
}

func dumpPatterns(ps []ast.Pattern) string {
	parts := make([]string, len(ps))
	for i, p := range ps {
		parts[i] = dumpPattern(p)
	}
	return strings.Join(parts, ", ")
}

func dumpPattern(p ast.Pattern) string {
	switch n := p.(type) {
	case *ast.MatchValue:
		return "MV(" + dumpExpr(n.Value) + ")"
	case *ast.MatchSingleton:
		return "MSing(" + constRepr(n.Value) + ")"
	case *ast.MatchSequence:
		return "MSeq(" + dumpPatterns(n.Patterns) + ")"
	case *ast.MatchMapping:
		var parts []string
		for i, k := range n.Keys {
			parts = append(parts, dumpExpr(k)+": "+dumpPattern(n.Patterns[i]))
		}
		if n.Rest != "" {
			parts = append(parts, "**"+n.Rest)
		}
		return "MMap(" + strings.Join(parts, ", ") + ")"
	case *ast.MatchClass:
		var parts []string
		if len(n.Patterns) > 0 {
			parts = append(parts, dumpPatterns(n.Patterns))
		}
		for i, k := range n.KwdAttrs {
			parts = append(parts, k+"="+dumpPattern(n.KwdPatterns[i]))
		}
		return fmt.Sprintf("MCls(%s; %s)", dumpExpr(n.Cls), strings.Join(parts, ", "))
	case *ast.MatchStar:
		if n.Name == "" {
			return "MStar(_)"
		}
		return "MStar(" + n.Name + ")"
	case *ast.MatchAs:
		switch {
		case n.Pattern == nil && n.Name == "":
			return "MWild"
		case n.Pattern == nil:
			return "MCap(" + n.Name + ")"
		default:
			return fmt.Sprintf("MAs(%s, %s)", dumpPattern(n.Pattern), n.Name)
		}
	case *ast.MatchOr:
		return "MOr(" + dumpPatterns(n.Patterns) + ")"
	}
	return fmt.Sprintf("?%T", p)
}
