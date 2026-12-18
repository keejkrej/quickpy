package pyvm

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"unicode/utf8"
)

// Logical guest memory includes every operand, local, and arena allocation.
// The arena is monotonic for one execution. Charging strings at every use
// also bounds amplification when serializing aliased values. These limits
// do not describe the Go process's RSS.
const (
	maxMemory  = 64 << 20
	maxFrames  = 256
	maxStack   = 8192
	maxDepth   = 64
	maxItems   = 1 << 18
	frameCost  = 160
	objectCost = 144
	slotCost   = 80
)

func memoryLimit(n int64) int64 {
	if n == 0 {
		return maxMemory
	}
	return min(n, maxMemory)
}

func (m *Machine) charge(n int64) error {
	if n < 0 || m.limit < m.used || n > m.limit-m.used {
		return fmt.Errorf("%w: memory", ErrLimit)
	}
	m.used += n
	return nil
}

// The zero value is None. A nonzero Ref addresses an object in Heap.
type value struct {
	Kind string  `json:"k,omitempty"`
	I    int64   `json:"i,omitempty"`
	F    float64 `json:"f"` // omitempty would lose the sign of -0.0 on resume.
	S    string  `json:"s,omitempty"`
	Ref  int     `json:"r,omitempty"`
}

// Items holds sequence elements, alternating dictionary keys/values,
// the single iterator source, ordered coroutine arguments, or a tool call's
// name and argument container until the host resolves it. The dict
// lookup index is derived and rebuilt on restore.
type object struct {
	Kind      string
	Items     []value `json:",omitempty"`
	Start     int64   `json:",omitempty"`
	Step      int64   `json:",omitempty"`
	Size      int64   `json:",omitempty"`
	Cursor    int64   `json:",omitempty"`
	DictSize  int64   `json:",omitempty"` // number of keys when iteration began
	Exhausted bool    `json:",omitempty"`
	Function  int     `json:",omitempty"`
	Used      bool    `json:",omitempty"`
	index     map[value]int
}

func integer(i int64) value { return value{Kind: "int", I: i} }
func str(s string) value    { return value{Kind: "str", S: s} }
func boolean(b bool) value {
	if b {
		return value{Kind: "bool", I: 1}
	}
	return value{Kind: "bool"}
}

func floating(f float64) (value, error) {
	if math.IsInf(f, 0) || math.IsNaN(f) {
		return value{}, fmt.Errorf("%w: non-finite float", ErrLimit)
	}
	return value{Kind: "float", F: f}, nil
}

func (v value) cost() int64                { return slotCost + int64(len(v.S)) }
func localCost(name string, v value) int64 { return v.cost() + 48 + int64(len(name)) }

func (f *frame) cost() int64 {
	n := int64(frameCost)
	for name, v := range f.Locals {
		n += localCost(name, v)
	}
	for _, v := range f.Stack {
		n += v.cost()
	}
	return n
}

func (o *object) cost() int64 {
	n := int64(objectCost)
	for _, v := range o.Items {
		n += v.cost()
	}
	if o.Kind == "dict" {
		n += int64(len(o.Items)/2) * slotCost
	}
	return n
}

func (m *Machine) obj(v value) *object { return m.Heap[v.Ref-1] }

func (m *Machine) allocate(o *object) (value, error) {
	if len(m.Heap) >= maxItems || len(o.Items) > maxItems {
		return value{}, ErrLimit
	}
	if err := m.charge(o.cost()); err != nil {
		return value{}, err
	}
	m.Heap = append(m.Heap, o)
	return value{Kind: o.Kind, Ref: len(m.Heap)}, nil
}

func (m *Machine) truth(v value) bool {
	switch v.Kind {
	case "":
		return false
	case "int", "bool":
		return v.I != 0
	case "float":
		return v.F != 0
	case "str":
		return len(v.S) != 0
	case "list", "tuple", "dict":
		return len(m.obj(v).Items) != 0
	case "range":
		return m.obj(v).Size != 0
	}
	return true
}

func (m *Machine) importValue(x any) (value, error) {
	return m.fromHost(x, 0)
}

func (m *Machine) fromHost(x any, depth int) (value, error) {
	if depth > maxDepth {
		return value{}, fmt.Errorf("%w: host value depth or cycle", ErrLimit)
	}
	switch x := x.(type) {
	case nil:
		return value{}, nil
	case bool:
		return boolean(x), nil
	case int64:
		return integer(x), nil
	case float64:
		return floating(x)
	case string:
		if int64(len(x)) > m.limit-m.used {
			return value{}, ErrLimit
		}
		if !utf8.ValidString(x) {
			return value{}, errors.New("invalid UTF-8 string")
		}
		return str(x), nil
	case []any:
		if len(x) > maxItems || int64(len(x))*slotCost > m.limit-m.used {
			return value{}, ErrLimit
		}
		v, err := m.allocate(&object{Kind: "list"})
		if err != nil {
			return value{}, err
		}
		for _, raw := range x {
			item, err := m.fromHost(raw, depth+1)
			if err != nil {
				return value{}, err
			}
			if err = m.append(v, item); err != nil {
				return value{}, err
			}
		}
		return v, nil
	case map[string]any:
		if len(x) > maxItems/2 || int64(len(x))*3*slotCost > m.limit-m.used {
			return value{}, ErrLimit
		}
		v, err := m.dictionary(nil)
		if err != nil {
			return value{}, err
		}
		keys := make([]string, 0, len(x))
		remaining := m.limit - m.used
		for k := range x {
			remaining -= int64(len(k))
			if remaining < 0 {
				return value{}, ErrLimit
			}
			if !utf8.ValidString(k) {
				return value{}, errors.New("invalid UTF-8 key")
			}
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			item, err := m.fromHost(x[k], depth+1)
			if err != nil {
				return value{}, err
			}
			if err = m.setItem(v, str(k), item); err != nil {
				return value{}, err
			}
		}
		return v, nil
	}
	return value{}, fmt.Errorf("unsupported host value %T", x)
}

// Every visit is charged, including repeated references. Reserving child
// slots before allocation bounds even a small DAG with exponential fan-out.
type walk struct {
	left int64
	path map[int]bool
}

func (w *walk) spend(n int64) error {
	w.left -= n
	if w.left < 0 {
		return fmt.Errorf("%w: value expansion", ErrLimit)
	}
	return nil
}

func (m *Machine) export(v value) (any, error) {
	w := walk{left: m.limit, path: make(map[int]bool)}
	return m.toHost(v, &w)
}

func (m *Machine) toHost(v value, w *walk) (any, error) {
	if len(w.path) > maxDepth {
		return nil, fmt.Errorf("%w: value depth", ErrLimit)
	}
	if err := w.spend(int64(len(v.S))); err != nil {
		return nil, err
	}
	switch v.Kind {
	case "":
		return nil, nil
	case "bool":
		return v.I != 0, nil
	case "int":
		return v.I, nil
	case "float":
		return v.F, nil
	case "str":
		return v.S, nil
	case "list", "tuple", "dict":
		if w.path[v.Ref] {
			return nil, errors.New("cyclic value cannot cross host boundary")
		}
		w.path[v.Ref] = true
		defer delete(w.path, v.Ref)
		items := m.obj(v).Items
		if err := w.spend(objectCost + int64(len(items))*slotCost); err != nil {
			return nil, err
		}
		if v.Kind == "dict" {
			d := make(map[string]any, len(items)/2)
			for i := 0; i < len(items); i += 2 {
				k := items[i]
				if k.Kind != "str" {
					return nil, errors.New("host object keys must be strings")
				}
				if err := w.spend(int64(len(k.S))); err != nil {
					return nil, err
				}
				x, err := m.toHost(items[i+1], w)
				if err != nil {
					return nil, err
				}
				d[k.S] = x
			}
			return d, nil
		}
		a := make([]any, len(items))
		for i, item := range items {
			x, err := m.toHost(item, w)
			if err != nil {
				return nil, err
			}
			a[i] = x
		}
		return a, nil
	}
	return nil, fmt.Errorf("cannot export %s", v.Kind)
}
