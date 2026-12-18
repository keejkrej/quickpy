package pyvm

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"strings"
)

func (v value) isInt() bool   { return v.Kind == "int" || v.Kind == "bool" }
func (v value) numeric() bool { return v.isInt() || v.Kind == "float" }
func (v value) number() float64 {
	if v.Kind == "float" {
		return v.F
	}
	return float64(v.I)
}

func (m *Machine) unary(op string, v value) (value, error) {
	switch {
	case op == "not":
		return boolean(!m.truth(v)), nil
	case op == "~" && v.isInt():
		return integer(^v.I), nil
	case op == "+" && v.isInt():
		return integer(v.I), nil
	case op == "-" && v.isInt():
		return intOp("-", 0, v.I)
	case op == "+" && v.Kind == "float":
		return v, nil
	case op == "-" && v.Kind == "float":
		return floating(-v.F)
	}
	return value{}, fmt.Errorf("invalid operand for %s", op)
}

func (m *Machine) inPlace(op string, a, b value) (value, error) {
	if a.Kind == "list" {
		switch op {
		case "+":
			return a, m.extendList(a, b)
		case "*":
			if !b.isInt() {
				return value{}, errors.New("list repetition expects an integer")
			}
			o := m.obj(a)
			if b.I <= 0 {
				m.used -= o.cost() - objectCost
				o.Items = nil
				return a, nil
			}
			return a, m.appendCopies(o, o.Items, b.I-1)
		}
	}
	return m.binary(op, a, b)
}

func (m *Machine) binary(op string, a, b value) (value, error) {
	if op == "+" && a.Kind == b.Kind {
		switch a.Kind {
		case "str":
			if int64(len(a.S)+len(b.S)) > m.limit-m.used {
				return value{}, ErrLimit
			}
			return str(a.S + b.S), nil
		case "list", "tuple":
			x, y := m.obj(a).Items, m.obj(b).Items
			n := len(x) + len(y)
			if n > maxItems || int64(n)*slotCost > m.limit-m.used {
				return value{}, ErrLimit
			}
			items := make([]value, n)
			copy(items, x)
			copy(items[len(x):], y)
			return m.allocate(&object{Kind: a.Kind, Items: items})
		}
	}
	if op == "*" {
		if a.isInt() && !b.numeric() {
			a, b = b, a
		}
		if b.isInt() {
			switch a.Kind {
			case "str":
				if len(a.S) == 0 || b.I <= 0 {
					return str(""), nil
				}
				if b.I > (m.limit-m.used)/int64(len(a.S)) {
					return value{}, ErrLimit
				}
				return str(strings.Repeat(a.S, int(b.I))), nil
			case "list", "tuple":
				return m.sequence(a.Kind, m.obj(a).Items, b.I)
			}
		}
	}
	if a.isInt() && b.isInt() && op != "/" && !(op == "**" && b.I < 0) {
		result, err := intOp(op, a.I, b.I)
		if a.Kind == "bool" && b.Kind == "bool" && (op == "&" || op == "|" || op == "^") {
			return boolean(result.I != 0), err
		}
		return result, err
	}
	if a.numeric() && b.numeric() {
		x, y := a.number(), b.number()
		if (op == "/" || op == "//" || op == "%") && y == 0 {
			return value{}, errors.New("division by zero")
		}
		switch op {
		case "+":
			return floating(x + y)
		case "-":
			return floating(x - y)
		case "*":
			return floating(x * y)
		case "/":
			return floating(x / y)
		case "//", "%":
			q, r := floatDivMod(x, y)
			if op == "//" {
				return floating(q)
			}
			return floating(r)
		case "**":
			return floating(math.Pow(x, y))
		}
	}
	return value{}, fmt.Errorf("unsupported operands for %s: %s and %s", op, a.Kind, b.Kind)
}

// Derive the quotient from the remainder: x/y may round up to an integer
// even when the exact quotient is just below it (e.g. 1.0 // 0.1).
func floatDivMod(x, y float64) (float64, float64) {
	r := math.Mod(x, y)
	q := (x - r) / y
	if r == 0 {
		r = math.Copysign(0, y)
	} else if (r < 0) != (y < 0) {
		r += y
		q--
	}
	if q == 0 {
		return math.Copysign(0, x/y), r
	}
	// The adjusted quotient is integral apart from rounding error.
	whole := math.Floor(q)
	if q-whole > 0.5 {
		whole++
	}
	return whole, r
}

var errOverflow = fmt.Errorf("%w: integer outside int64", ErrLimit)

func multiply(x, y int64) (int64, error) {
	r := x * y
	if x != 0 && (r/x != y || x == -1 && y == math.MinInt64) {
		return 0, errOverflow
	}
	return r, nil
}

func intOp(op string, x, y int64) (value, error) {
	switch op {
	case "+":
		r := x + y
		if (r^x)&(r^y) < 0 {
			return value{}, errOverflow
		}
		return integer(r), nil
	case "-":
		r := x - y
		if (x^y)&(r^x) < 0 {
			return value{}, errOverflow
		}
		return integer(r), nil
	case "*":
		r, err := multiply(x, y)
		return integer(r), err
	case "//", "%":
		if y == 0 {
			return value{}, errors.New("division by zero")
		}
		q, r := x/y, x%y
		if r != 0 && (r < 0) != (y < 0) {
			q--
			r += y
		}
		if op == "%" {
			return integer(r), nil
		}
		if x == math.MinInt64 && y == -1 {
			return value{}, errOverflow
		}
		return integer(q), nil
	case "**":
		r := int64(1)
		var err error
		for y > 0 {
			if y&1 == 1 {
				r, err = multiply(r, x)
				if err != nil {
					return value{}, err
				}
			}
			y >>= 1
			if y != 0 {
				x, err = multiply(x, x)
				if err != nil {
					return value{}, err
				}
			}
		}
		return integer(r), nil
	case "&":
		return integer(x & y), nil
	case "|":
		return integer(x | y), nil
	case "^":
		return integer(x ^ y), nil
	case "<<", ">>":
		if y < 0 {
			return value{}, errors.New("negative shift count")
		}
		if op == ">>" {
			return integer(x >> y), nil
		}
		r := x << y
		if r>>y != x {
			return value{}, errOverflow
		}
		return integer(r), nil
	}
	return value{}, fmt.Errorf("unsupported integer operator %q", op)
}

// Keep int64 precision for mixed comparisons above 2^53.
func numericOrder(a, b value) int {
	if a.isInt() && b.isInt() {
		return cmp.Compare(a.I, b.I)
	}
	if a.Kind == "float" && b.isInt() {
		return -numericOrder(b, a)
	}
	if a.isInt() && b.F >= math.MinInt64 && b.F < 1<<63 {
		if c := cmp.Compare(a.I, int64(b.F)); c != 0 {
			return c
		}
	}
	if a.isInt() && b.F >= 1<<63 {
		return -1
	}
	return cmp.Compare(a.number(), b.number())
}

func (m *Machine) compare(op string, a, b value) (value, error) {
	w := &walk{left: m.limit}
	switch op {
	case "is", "is not":
		return boolean((a == b) == (op == "is")), nil
	case "==", "!=":
		eq, err := m.equal(a, b, w, 0)
		return boolean(eq == (op == "==")), err
	case "in", "not in":
		ok, err := m.contains(a, b, w)
		return boolean(ok == (op == "in")), err
	}
	var c int
	switch {
	case a.numeric() && b.numeric():
		c = numericOrder(a, b)
	case a.Kind == "str" && b.Kind == "str":
		c = strings.Compare(a.S, b.S)
	default:
		return value{}, fmt.Errorf("cannot order %s and %s", a.Kind, b.Kind)
	}
	switch op {
	case "<":
		return boolean(c < 0), nil
	case "<=":
		return boolean(c <= 0), nil
	case ">":
		return boolean(c > 0), nil
	case ">=":
		return boolean(c >= 0), nil
	}
	return value{}, errors.New("invalid comparison")
}

func (m *Machine) equal(a, b value, w *walk, depth int) (bool, error) {
	if depth > maxDepth {
		return false, ErrLimit
	}
	if err := w.spend(slotCost + int64(min(len(a.S), len(b.S)))); err != nil {
		return false, err
	}
	if a.numeric() && b.numeric() {
		return numericOrder(a, b) == 0, nil
	}
	if a == b {
		return true, nil
	}
	if a.Kind == "range" && b.Kind == "range" {
		x, y := m.obj(a), m.obj(b)
		return x.Size == y.Size && (x.Size == 0 || x.Start == y.Start) &&
			(x.Size < 2 || x.Step == y.Step), nil
	}
	if a.Kind != b.Kind || (a.Kind != "list" && a.Kind != "tuple" && a.Kind != "dict") {
		return false, nil
	}
	x, y := m.obj(a), m.obj(b)
	if len(x.Items) != len(y.Items) {
		return false, nil
	}
	for i := 0; i < len(x.Items); i++ {
		j := i
		if a.Kind == "dict" {
			if err := w.spend(x.Items[i].cost()); err != nil {
				return false, err
			}
			k, _ := dictKey(x.Items[i])
			var ok bool
			j, ok = y.index[k]
			if !ok {
				return false, nil
			}
			i++
		}
		eq, err := m.equal(x.Items[i], y.Items[j], w, depth+1)
		if err != nil || !eq {
			return eq, err
		}
	}
	return true, nil
}

func (m *Machine) contains(v, container value, w *walk) (bool, error) {
	switch container.Kind {
	case "str":
		if v.Kind == "str" {
			return strings.Contains(container.S, v.S), nil
		}
	case "dict":
		k, err := dictKey(v)
		_, ok := m.obj(container).index[k]
		return ok, err
	case "list", "tuple":
		for _, x := range m.obj(container).Items {
			eq, err := m.equal(v, x, w, 0)
			if err != nil || eq {
				return eq, err
			}
		}
		return false, nil
	case "range":
		k, _ := dictKey(v)
		o := m.obj(container)
		if k.Kind != "int" || (o.Step > 0 && k.I < o.Start) || (o.Step < 0 && k.I > o.Start) {
			return false, nil
		}
		d, s := uint64(k.I)-uint64(o.Start), uint64(o.Step)
		if o.Step < 0 {
			d, s = -d, -s
		}
		return d%s == 0 && d/s < uint64(o.Size), nil
	}
	return false, errors.New("invalid membership test")
}
