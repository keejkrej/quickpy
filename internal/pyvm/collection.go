package pyvm

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"unicode/utf8"
)

func (m *Machine) sequence(kind string, items []value, count int64) (value, error) {
	v, err := m.allocate(&object{Kind: kind})
	if err != nil {
		return value{}, err
	}
	return v, m.appendCopies(m.obj(v), items, count)
}

// items is the original slice even when the destination grows, so a += a
// and a *= n copy exactly the initial elements, including self-references.
func (m *Machine) appendCopies(o *object, items []value, count int64) error {
	if len(items) == 0 || count <= 0 {
		return nil
	}
	if count > int64((maxItems-len(o.Items))/len(items)) {
		return ErrLimit
	}
	var cost int64
	for _, v := range items {
		cost += v.cost()
	}
	if count > (m.limit-m.used)/cost {
		return ErrLimit
	}
	m.used += count * cost
	o.Items = slices.Grow(o.Items, len(items)*int(count))
	for range count {
		o.Items = append(o.Items, items...)
	}
	return nil
}

func (m *Machine) extendList(list, src value) error {
	dst := m.obj(list)
	switch src.Kind {
	case "list", "tuple":
		return m.appendCopies(dst, m.obj(src).Items, 1)
	case "range":
		if m.obj(src).Size > int64(maxItems-len(dst.Items)) {
			return ErrLimit
		}
	}
	it, err := m.iterator(src)
	if err != nil {
		return err
	}
	for {
		next, ok, err := m.next(it)
		if err != nil || !ok {
			return err
		}
		if err := m.append(list, next); err != nil {
			return err
		}
	}
}

func (m *Machine) append(list, v value) error {
	o := m.obj(list)
	if len(o.Items) >= maxItems {
		return ErrLimit
	}
	if err := m.charge(v.cost()); err != nil {
		return err
	}
	o.Items = append(o.Items, v)
	return nil
}

func (m *Machine) dictionary(items []value) (value, error) {
	d, err := m.allocate(&object{Kind: "dict", index: make(map[value]int)})
	if err != nil {
		return value{}, err
	}
	for i := 0; i < len(items); i += 2 {
		if err = m.setItem(d, items[i], items[i+1]); err != nil {
			return value{}, err
		}
	}
	return d, nil
}

// Python treats True, 1, and 1.0 as the same key. Keep the original key
// in Items for iteration; normalize only the derived lookup index.
func dictKey(v value) (value, error) {
	switch v.Kind {
	case "", "str", "int":
	case "bool":
		v = integer(v.I)
	case "float":
		if v.F >= math.MinInt64 && v.F < 1<<63 && float64(int64(v.F)) == v.F {
			v = integer(int64(v.F))
		}
	default:
		return value{}, fmt.Errorf("unsupported dictionary key: %s", v.Kind)
	}
	return v, nil
}

func (m *Machine) setItem(container, k, v value) error {
	switch container.Kind {
	case "dict":
		key, err := dictKey(k)
		if err != nil {
			return err
		}
		o := m.obj(container)
		i, ok := o.index[key]
		if !ok {
			if len(o.Items) >= maxItems {
				return ErrLimit
			}
			if err := m.charge(k.cost() + v.cost() + slotCost); err != nil {
				return err
			}
			o.index[key] = len(o.Items) + 1
			o.Items = append(o.Items, k, v)
			return nil
		}
		return m.replace(o, i, v)
	case "list":
		o := m.obj(container)
		i, err := position(k, int64(len(o.Items)))
		if err != nil {
			return err
		}
		return m.replace(o, i, v)
	}
	return errors.New("object does not support item assignment")
}

func (m *Machine) replace(o *object, i int, v value) error {
	m.used -= o.Items[i].cost()
	if err := m.charge(v.cost()); err != nil {
		return err
	}
	o.Items[i] = v
	return nil
}

func position(key value, n int64) (int, error) {
	if !key.isInt() {
		return 0, errors.New("expected integer index")
	}
	i := key.I
	if i < 0 {
		i += n
	}
	if i < 0 || i >= n {
		return 0, errors.New("index out of range")
	}
	return int(i), nil
}

func (m *Machine) item(v, k value) (value, error) {
	if v.Kind == "dict" {
		key, err := dictKey(k)
		if err != nil {
			return value{}, err
		}
		o := m.obj(v)
		i, ok := o.index[key]
		if !ok {
			return value{}, errors.New("dictionary key not found")
		}
		return o.Items[i], nil
	}
	n, err := m.length(v)
	if err != nil {
		return value{}, err
	}
	i, err := position(k, n)
	if err != nil {
		return value{}, err
	}
	switch v.Kind {
	case "str":
		for _, r := range v.S {
			if i == 0 {
				return str(string(r)), nil
			}
			i--
		}
		return value{}, errors.New("invalid string index")
	case "range":
		o := m.obj(v)
		return integer(o.Start + int64(i)*o.Step), nil
	}
	return m.obj(v).Items[i], nil
}

func (m *Machine) length(v value) (int64, error) {
	switch v.Kind {
	case "str":
		return int64(utf8.RuneCountInString(v.S)), nil
	case "dict":
		return int64(len(m.obj(v).Items) / 2), nil
	case "list", "tuple":
		return int64(len(m.obj(v).Items)), nil
	case "range":
		return m.obj(v).Size, nil
	}
	return 0, errors.New("object has no length")
}

// A range always takes constant space. Unsigned subtraction represents
// distances spanning both ends of int64 without signed overflow.
func (m *Machine) makeRange(args []value) (value, error) {
	if len(args) < 1 || len(args) > 3 {
		return value{}, errors.New("range expects 1 to 3 arguments")
	}
	for _, v := range args {
		if !v.isInt() {
			return value{}, errors.New("range expects integers")
		}
	}
	start, stop, step := int64(0), args[0].I, int64(1)
	if len(args) >= 2 {
		start, stop = stop, args[1].I
	}
	if len(args) == 3 {
		step = args[2].I
	}
	var n uint64
	switch {
	case step == 0:
		return value{}, errors.New("range step must not be zero")
	case step > 0 && start < stop:
		n = 1 + (uint64(stop)-uint64(start)-1)/uint64(step)
	case step < 0 && start > stop:
		n = 1 + (uint64(start)-uint64(stop)-1)/-uint64(step)
	}
	if n > math.MaxInt64 {
		return value{}, ErrLimit
	}
	return m.allocate(&object{Kind: "range", Start: start, Step: step, Size: int64(n)})
}

func iterable(v value) bool {
	switch v.Kind {
	case "str", "list", "tuple", "dict", "range":
		return true
	}
	return false
}

func (m *Machine) iterator(v value) (value, error) {
	if v.Kind == "iterator" {
		return v, nil
	}
	if !iterable(v) {
		return value{}, errors.New("object is not iterable")
	}
	it := &object{Kind: "iterator", Items: []value{v}}
	if v.Kind == "dict" {
		it.DictSize = int64(len(m.obj(v).Items) / 2)
	}
	return m.allocate(it)
}

func (m *Machine) next(it value) (value, bool, error) {
	if it.Kind != "iterator" {
		return value{}, false, errors.New("expected iterator")
	}
	o := m.obj(it)
	if o.Exhausted {
		return value{}, false, nil
	}
	v := o.Items[0]
	i := o.Cursor
	if v.Kind == "str" {
		if i >= int64(len(v.S)) {
			return value{}, false, nil
		}
		r, n := utf8.DecodeRuneInString(v.S[i:])
		o.Cursor += int64(n)
		return str(string(r)), true, nil
	}
	n, err := m.length(v)
	if err != nil {
		return value{}, false, err
	}
	if v.Kind == "dict" && n != o.DictSize {
		return value{}, false, errors.New("dictionary changed size during iteration")
	}
	if i >= n {
		// Exhaustion is observed on the read past the last item. A list
		// can grow between yielding its last item and this read.
		o.Exhausted = v.Kind == "list" || v.Kind == "dict"
		return value{}, false, nil
	}
	o.Cursor++
	src := m.obj(v)
	switch v.Kind {
	case "range":
		return integer(src.Start + i*src.Step), true, nil
	case "dict":
		return src.Items[i*2], true, nil
	}
	return src.Items[i], true, nil
}

func (m *Machine) unpack(v value, n int) error {
	it, err := m.iterator(v)
	if err != nil {
		return err
	}
	items := make([]value, n)
	for i := 0; i <= n; i++ {
		x, ok, err := m.next(it)
		if err != nil {
			return err
		}
		if ok != (i < n) {
			return fmt.Errorf("expected %d values to unpack", n)
		}
		if ok {
			items[n-i-1] = x
		}
	}
	for _, item := range items {
		if err := m.push(item); err != nil {
			return err
		}
	}
	return nil
}
