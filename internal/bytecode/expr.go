package bytecode

import (
	"fmt"
	"math"
	"math/big"
	"strconv"
	"unicode/utf8"

	"github.com/keejkrej/quickpy/internal/python/ast"
)

var binaryOps = map[ast.Operator]string{
	ast.Add: "+", ast.Sub: "-", ast.Mult: "*", ast.Div: "/", ast.FloorDiv: "//", ast.Mod: "%", ast.Pow: "**",
	ast.LShift: "<<", ast.RShift: ">>", ast.BitOr: "|", ast.BitXor: "^", ast.BitAnd: "&",
}

var unaryOps = map[ast.UnaryOperator]string{
	ast.Invert: "~", ast.Not: "not", ast.UAdd: "+", ast.USub: "-",
}

var comparisons = map[ast.CmpOp]string{
	ast.Eq: "==", ast.NotEq: "!=", ast.Lt: "<", ast.LtE: "<=", ast.Gt: ">", ast.GtE: ">=",
	ast.Is: "is", ast.IsNot: "is not", ast.In: "in", ast.NotIn: "not in",
}

func (c *compiler) expr(e ast.Expr) error {
	line := e.Pos().Line
	if err := c.enter(line); err != nil {
		return err
	}
	defer c.leave()

	switch n := e.(type) {
	case *ast.Constant:
		return c.constant(n)
	case *ast.Name:
		c.emit(line, Load, 0, n.Id)
	case *ast.Attribute:
		if err := c.expr(n.Value); err != nil {
			return err
		}
		c.emit(line, Attr, 0, n.Attr)
	case *ast.Subscript:
		if err := c.expr(n.Value); err != nil {
			return err
		}
		if err := c.expr(n.Slice); err != nil {
			return err
		}
		c.emit(line, GetItem, 0, "")
	case *ast.List:
		return c.sequence(line, List, n.Elts)
	case *ast.Tuple:
		return c.sequence(line, Tuple, n.Elts)
	case *ast.Dict:
		for i, k := range n.Keys {
			if k == nil {
				return fmt.Errorf("line %d: dictionary unpacking is unsupported", n.Values[i].Pos().Line)
			}
			if err := c.expr(k); err != nil {
				return err
			}
			if err := c.expr(n.Values[i]); err != nil {
				return err
			}
		}
		c.emit(line, Dict, len(n.Keys), "")
	case *ast.UnaryOp:
		// The magnitude of MinInt64 cannot fit in a positive int64.
		if lit, ok := n.Operand.(*ast.Constant); ok && n.Op == ast.USub {
			if v, ok := lit.Value.(*big.Int); ok && v.IsUint64() && v.Uint64() == 1<<63 {
				c.emit(line, Int, 0, "-9223372036854775808")
				return nil
			}
		}
		if err := c.expr(n.Operand); err != nil {
			return err
		}
		c.emit(line, Unary, 0, unaryOps[n.Op])
	case *ast.BinOp:
		if err := c.expr(n.Left); err != nil {
			return err
		}
		return c.binary(line, Binary, n.Op, n.Right)
	case *ast.Compare:
		return c.compare(n)
	case *ast.BoolOp:
		stop := JumpFalse
		if n.Op == ast.Or {
			stop = JumpTrue
		}
		var jumps []int
		for i, operand := range n.Values {
			if i != 0 {
				jumps = append(jumps, c.shortCircuit(line, stop))
			}
			if err := c.expr(operand); err != nil {
				return err
			}
		}
		c.patch(jumps...)
	case *ast.IfExp:
		if err := c.expr(n.Test); err != nil {
			return err
		}
		no := c.emit(line, JumpFalse, 0, "")
		if err := c.expr(n.Body); err != nil {
			return err
		}
		end := c.emit(line, Jump, 0, "")
		c.patch(no)
		if err := c.expr(n.OrElse); err != nil {
			return err
		}
		c.patch(end)
	case *ast.Call:
		return c.call(n)
	case *ast.Await:
		if c.program == nil && !c.Async {
			return fmt.Errorf("line %d: await outside async function or module", line)
		}
		if err := c.expr(n.Value); err != nil {
			return err
		}
		c.emit(line, Await, 0, "")
	default:
		return fmt.Errorf("line %d: unsupported expression %T", line, e)
	}
	return nil
}

func (c *compiler) constant(n *ast.Constant) error {
	line := n.Pos().Line
	switch v := n.Value.(type) {
	case nil:
		c.emit(line, None, 0, "")
	case bool:
		op := False
		if v {
			op = True
		}
		c.emit(line, op, 0, "")
	case string:
		if !utf8.ValidString(v) {
			return fmt.Errorf("line %d: invalid Unicode string", line)
		}
		c.emit(line, String, 0, v)
	case int64:
		c.emit(line, Int, 0, strconv.FormatInt(v, 10))
	case *big.Int:
		return fmt.Errorf("line %d: integer outside int64", line)
	case float64:
		if math.IsInf(v, 0) {
			return fmt.Errorf("line %d: floating-point literal out of range", line)
		}
		c.emit(line, Float, 0, strconv.FormatFloat(v, 'g', -1, 64))
	default:
		return fmt.Errorf("line %d: unsupported literal %T", line, v)
	}
	return nil
}

func (c *compiler) sequence(line int, op Op, elements []ast.Expr) error {
	for _, e := range elements {
		if err := c.expr(e); err != nil {
			return err
		}
	}
	c.emit(line, op, len(elements), "")
	return nil
}

func (c *compiler) binary(line int, opcode Op, op ast.Operator, right ast.Expr) error {
	text, ok := binaryOps[op]
	if !ok {
		return fmt.Errorf("line %d: unsupported operator %s", line, op)
	}
	if err := c.expr(right); err != nil {
		return err
	}
	c.emit(line, opcode, 0, text)
	return nil
}

// Keep the tested operand as the result only when the jump is taken.
func (c *compiler) shortCircuit(line int, op Op) int {
	c.emit(line, Dup, 0, "")
	i := c.emit(line, op, 0, "")
	c.emit(line, Pop, 0, "")
	return i
}

func (c *compiler) compare(n *ast.Compare) error {
	line := n.Pos().Line
	if err := c.expr(n.Left); err != nil {
		return err
	}
	var jumps []int
	for i, right := range n.Comparators {
		if err := c.expr(right); err != nil {
			return err
		}
		more := i+1 < len(n.Ops)
		if more {
			// A chained comparison evaluates the middle expression once.
			// No other expression runs between saving and reloading it.
			c.emit(line, Dup, 0, "")
			c.emit(line, Store, 0, ".compare")
		}
		c.emit(line, Compare, 0, comparisons[n.Ops[i]])
		if more {
			jumps = append(jumps, c.shortCircuit(line, JumpFalse))
			c.emit(line, Load, 0, ".compare")
		}
	}
	if len(jumps) != 0 {
		c.patch(jumps...)
		c.clearTemp(line, ".compare")
	}
	return nil
}

func (c *compiler) call(n *ast.Call) error {
	if err := c.expr(n.Func); err != nil {
		return err
	}
	for _, a := range n.Args {
		if err := c.expr(a); err != nil {
			return err
		}
	}
	var names []string
	seen := make(map[string]bool)
	for _, k := range n.Keywords {
		if k.Arg == "" || seen[k.Arg] || k.Arg == "__debug__" {
			return fmt.Errorf("line %d: unsupported or duplicate keyword %q", k.Pos().Line, k.Arg)
		}
		seen[k.Arg] = true
		names = append(names, k.Arg)
		if err := c.expr(k.Value); err != nil {
			return err
		}
	}
	i := c.emit(n.Pos().Line, Call, len(n.Args)+len(names), "")
	c.Code[i].Names = names
	return nil
}

func (c *compiler) bind(line int, name string) error {
	if name == "__debug__" {
		return fmt.Errorf("line %d: cannot assign to __debug__", line)
	}
	c.emit(line, Store, 0, name)
	return nil
}

func (c *compiler) store(target ast.Expr) error {
	line := target.Pos().Line
	if err := c.enter(line); err != nil {
		return err
	}
	defer c.leave()

	var items []ast.Expr
	switch n := target.(type) {
	case *ast.Name:
		return c.bind(line, n.Id)
	case *ast.Subscript:
		if err := c.expr(n.Value); err != nil {
			return err
		}
		if err := c.expr(n.Slice); err != nil {
			return err
		}
		c.emit(line, SetItem, 0, "")
		return nil
	case *ast.List:
		items = n.Elts
	case *ast.Tuple:
		items = n.Elts
	default:
		return fmt.Errorf("line %d: unsupported assignment target %T", line, target)
	}
	c.emit(line, Unpack, len(items), "")
	for _, item := range items {
		if err := c.store(item); err != nil {
			return err
		}
	}
	return nil
}

func (c *compiler) augment(n *ast.AugAssign) error {
	line := n.Pos().Line
	switch target := n.Target.(type) {
	case *ast.Name:
		c.emit(line, Load, 0, target.Id)
		if err := c.binary(line, InPlace, n.Op, n.Value); err != nil {
			return err
		}
		return c.bind(line, target.Id)
	case *ast.Subscript:
		if err := c.loadAugmentedItem(line, target); err != nil {
			return err
		}
		if err := c.binary(line, InPlace, n.Op, n.Value); err != nil {
			return err
		}
		c.emit(line, Load, 0, ".object")
		c.emit(line, Load, 0, ".key")
		c.emit(line, SetItem, 0, "")
		c.clearTemp(line, ".object")
		c.clearTemp(line, ".key")
		return nil
	default:
		return fmt.Errorf("line %d: unsupported augmented assignment target %T", line, target)
	}
}

// Save object and key in frame-local slots that cannot be spelled as
// Python identifiers. Either expression (or the RHS) may suspend.
func (c *compiler) loadAugmentedItem(line int, target *ast.Subscript) error {
	if err := c.enter(target.Pos().Line); err != nil {
		return err
	}
	defer c.leave()

	if err := c.expr(target.Value); err != nil {
		return err
	}
	c.emit(line, Dup, 0, "")
	c.emit(line, Store, 0, ".object")
	if err := c.expr(target.Slice); err != nil {
		return err
	}
	c.emit(line, Dup, 0, "")
	c.emit(line, Store, 0, ".key")
	c.emit(line, GetItem, 0, "")
	return nil
}

func (c *compiler) clearTemp(line int, name string) {
	c.emit(line, None, 0, "")
	c.emit(line, Store, 0, name)
}
