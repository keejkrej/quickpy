package bytecode

import (
	"fmt"
	"strings"

	"github.com/keejkrej/quickpy/internal/python/ast"
	"github.com/keejkrej/quickpy/internal/python/parser"
)

// Compile checks the entire module, including unused functions and unreachable
// branches. On any syntax or compilation error, no program is returned.
func Compile(source string) (*Program, error) {
	// Python applies universal newlines even inside multiline string literals.
	if strings.ContainsRune(source, '\r') {
		source = strings.ReplaceAll(strings.ReplaceAll(source, "\r\n", "\n"), "\r", "\n")
	}
	if i := strings.IndexByte(source, 0); i >= 0 {
		return nil, fmt.Errorf("line %d: null byte in source", 1+strings.Count(source[:i], "\n"))
	}
	m, err := parser.Parse([]byte(source))
	if err != nil {
		return nil, fmt.Errorf("line %w", err)
	}

	p := &Program{Functions: make([]Function, 1)}
	c := compiler{Function: Function{Name: "<module>"}, program: p}
	if err := c.body(m.Body); err != nil {
		return nil, err
	}
	p.Functions[0] = c.Function
	return p, nil
}

const maxASTDepth = 200

type compiler struct {
	Function
	program *Program // Only the module can define functions; there are no closures.
	loop    *loop
	depth   int
}

// Flat source like a+b+c or x.y.z can produce a deep tree without any
// brackets. Count statements, expressions and targets on the current path.
func (c *compiler) enter(line int) error {
	if c.depth >= maxASTDepth {
		return fmt.Errorf("line %d: expression or block too complex", line)
	}
	c.depth++
	return nil
}

func (c *compiler) leave() { c.depth-- }

type loop struct {
	start  int
	iter   bool
	breaks []int
}

func (c *compiler) emit(line int, op Op, arg int, text string) int {
	i := len(c.Code)
	c.Code = append(c.Code, Instruction{Op: op, Line: line, Arg: arg, Text: text})
	return i
}

func (c *compiler) patch(pcs ...int) {
	for _, i := range pcs {
		c.Code[i].Arg = len(c.Code)
	}
}

func (c *compiler) body(stmts []ast.Stmt) error {
	if err := c.block(stmts); err != nil {
		return err
	}
	line := 1
	if len(stmts) > 0 {
		line = stmts[len(stmts)-1].End().Line
	}
	c.emit(line, None, 0, "")
	c.emit(line, Return, 0, "")
	return nil
}

func (c *compiler) block(stmts []ast.Stmt) error {
	for _, s := range stmts {
		if err := c.stmt(s); err != nil {
			return err
		}
	}
	return nil
}

func (c *compiler) stmt(s ast.Stmt) error {
	line := s.Pos().Line
	if err := c.enter(line); err != nil {
		return err
	}
	defer c.leave()

	switch n := s.(type) {
	case *ast.Pass:
		// No runtime effect.
	case *ast.ExprStmt:
		if err := c.expr(n.Value); err != nil {
			return err
		}
		c.emit(line, Pop, 0, "")
	case *ast.Return:
		if n.Value == nil {
			c.emit(line, None, 0, "")
		} else if err := c.expr(n.Value); err != nil {
			return err
		}
		c.emit(line, Return, 0, "")
	case *ast.Assign:
		if err := c.expr(n.Value); err != nil {
			return err
		}
		for i, target := range n.Targets {
			if i+1 < len(n.Targets) {
				c.emit(line, Dup, 0, "")
			}
			if err := c.store(target); err != nil {
				return err
			}
		}
	case *ast.AugAssign:
		return c.augment(n)
	case *ast.If:
		if err := c.expr(n.Test); err != nil {
			return err
		}
		no := c.emit(line, JumpFalse, 0, "")
		if err := c.block(n.Body); err != nil {
			return err
		}
		if len(n.OrElse) == 0 {
			c.patch(no)
			return nil
		}
		end := c.emit(line, Jump, 0, "")
		c.patch(no)
		if err := c.block(n.OrElse); err != nil {
			return err
		}
		c.patch(end)
	case *ast.While:
		start := len(c.Code)
		if err := c.expr(n.Test); err != nil {
			return err
		}
		stop := c.emit(line, JumpFalse, 0, "")
		return c.loopBody(loop{start: start}, stop, n.Body, n.OrElse)
	case *ast.For:
		if err := c.expr(n.Iter); err != nil {
			return err
		}
		c.emit(line, Iter, 0, "")
		next := c.emit(line, Next, 0, "")
		if err := c.store(n.Target); err != nil {
			return err
		}
		return c.loopBody(loop{start: next, iter: true}, next, n.Body, n.OrElse)
	case *ast.Break:
		if c.loop == nil {
			return fmt.Errorf("line %d: break outside loop", line)
		}
		if c.loop.iter {
			c.emit(line, Pop, 0, "")
		}
		c.loop.breaks = append(c.loop.breaks, c.emit(line, Jump, 0, ""))
	case *ast.Continue:
		if c.loop == nil {
			return fmt.Errorf("line %d: continue outside loop", line)
		}
		c.emit(line, Jump, c.loop.start, "")
	case *ast.FunctionDef:
		return c.define(n, false)
	case *ast.AsyncFunctionDef:
		return c.define((*ast.FunctionDef)(n), true)
	case *ast.Import:
		return c.imports("", n.Names)
	case *ast.ImportFrom:
		if n.Level != 0 || n.Module == "" {
			return fmt.Errorf("line %d: relative imports are unsupported", line)
		}
		return c.imports(n.Module, n.Names)
	default:
		return fmt.Errorf("line %d: unsupported statement %T", line, s)
	}
	return nil
}

func (c *compiler) loopBody(current loop, stop int, body, otherwise []ast.Stmt) error {
	outer := c.loop
	c.loop = &current
	if err := c.block(body); err != nil {
		return err
	}
	c.loop = outer
	c.emit(c.Code[stop].Line, Jump, current.start, "")
	// Exhaustion enters else. A break skips it, and break/continue in the
	// else suite refer to the enclosing loop.
	c.patch(stop)
	if err := c.block(otherwise); err != nil {
		return err
	}
	c.patch(current.breaks...)
	return nil
}

func (c *compiler) define(n *ast.FunctionDef, async bool) error {
	line := n.Pos().Line
	if c.program == nil {
		return fmt.Errorf("line %d: nested functions are unsupported", line)
	}
	if len(n.DecoratorList) != 0 {
		return fmt.Errorf("line %d: decorators are unsupported", n.DecoratorList[0].Pos().Line)
	}
	args := n.Args
	if n.Returns != nil || len(n.TypeParams) != 0 || len(args.PosOnlyArgs) != 0 ||
		len(args.KwOnlyArgs) != 0 || args.VarArg != nil || args.KwArg != nil || len(args.Defaults) != 0 {
		return fmt.Errorf("line %d: unsupported function signature", line)
	}
	fn := compiler{Function: Function{Name: n.Name, Async: async}, depth: c.depth}
	seen := make(map[string]bool)
	for _, a := range args.Args {
		if a.Annotation != nil || seen[a.Arg] || a.Arg == "__debug__" {
			return fmt.Errorf("line %d: unsupported or duplicate parameter %q", a.Pos().Line, a.Arg)
		}
		seen[a.Arg] = true
		fn.Params = append(fn.Params, a.Arg)
	}
	if err := fn.body(n.Body); err != nil {
		return err
	}
	c.emit(line, FunctionRef, len(c.program.Functions), "")
	c.program.Functions = append(c.program.Functions, fn.Function)
	return c.bind(line, n.Name)
}

func (c *compiler) imports(from string, aliases []*ast.Alias) error {
	for _, a := range aliases {
		line := a.Pos().Line
		module := from
		if module == "" {
			module = a.Name
		}
		if (module != "quickpy" && module != "asyncio") || a.Name == "*" {
			return fmt.Errorf("line %d: unsupported import %q", line, module)
		}
		c.emit(line, Import, 0, module)
		if from != "" {
			c.emit(line, Attr, 0, a.Name)
		}
		name := a.Name
		if a.AsName != "" {
			name = a.AsName
		}
		if err := c.bind(line, name); err != nil {
			return err
		}
	}
	return nil
}
