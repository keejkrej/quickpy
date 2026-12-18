package pyvm

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

func builtin(name string) bool {
	switch name {
	case "print", "len", "range", "str", "int", "float", "bool", "list", "tuple", "dict", "iter", "next":
		return true
	}
	return false
}

func attribute(v value, name string) (value, error) {
	switch v.Kind {
	case "module":
		switch v.S + "." + name {
		case "quickpy.tools":
			return value{Kind: "tools"}, nil
		case "quickpy.get_state", "quickpy.set_state", "quickpy.run", "quickpy.call", "asyncio.run":
			return value{Kind: "api", S: name}, nil
		}
	case "tools":
		if name != "" {
			return value{Kind: "tool", S: name}, nil
		}
	case "list":
		if name == "append" {
			return value{Kind: "method", Ref: v.Ref, S: name}, nil
		}
	case "dict":
		if name == "get" {
			return value{Kind: "method", Ref: v.Ref, S: name}, nil
		}
	}
	return value{}, fmt.Errorf("unknown attribute %q on %s", name, v.Kind)
}

func (m *Machine) call(fn value, args []value, names []string, event *Event) error {
	switch fn.Kind {
	case "function":
		return m.callFunction(int(fn.I), args, names)
	case "tool":
		return m.makeToolCall(fn.S, args, names)
	case "api":
		if fn.S == "call" {
			if len(args) <= len(names) || args[0].Kind != "str" {
				return errors.New("quickpy.call expects a tool name")
			}
			return m.makeToolCall(args[0].S, args[1:], names)
		}
	case "builtin":
		if fn.S == "print" {
			text, err := m.print(args, names)
			if err != nil {
				return err
			}
			event.Text = text
			return m.push(value{})
		}
	case "method":
	default:
		return errors.New("object is not callable")
	}
	if len(names) != 0 {
		return fmt.Errorf("%s does not accept keywords", fn.S)
	}
	var result value
	var err error
	switch fn.S {
	case "get_state":
		if len(args) != 0 {
			return errors.New("get_state expects no arguments")
		}
		result, err = m.clone(m.Stored)
	case "set_state":
		if len(args) != 1 {
			return errors.New("set_state expects one argument")
		}
		saved, err := m.clone(args[0])
		if err != nil {
			return err
		}
		m.used -= m.Stored.cost()
		if err := m.charge(saved.cost()); err != nil {
			return err
		}
		m.Stored, m.Written = saved, true
	case "run":
		if len(args) != 1 {
			return errors.New("run expects one awaitable")
		}
		return m.await(args[0], event)
	case "append":
		if len(args) != 1 {
			return errors.New("append expects one argument")
		}
		err = m.append(value{Kind: "list", Ref: fn.Ref}, args[0])
	case "get":
		if len(args) < 1 || len(args) > 2 {
			return errors.New("get expects a key and optional default")
		}
		key, e := dictKey(args[0])
		if e != nil {
			return e
		}
		o := m.obj(fn)
		if i, ok := o.index[key]; ok {
			result = o.Items[i]
		} else if len(args) == 2 {
			result = args[1]
		}
	case "range":
		result, err = m.makeRange(args)
	case "list", "tuple", "dict":
		result, err = m.construct(fn.S, args)
	default:
		if len(args) != 1 {
			return fmt.Errorf("%s expects one argument", fn.S)
		}
		result, err = m.convert(fn.S, args[0])
	}
	if err != nil {
		return err
	}
	return m.push(result)
}

func (m *Machine) clone(v value) (value, error) {
	raw, err := m.export(v)
	if err != nil {
		return value{}, err
	}
	return m.importValue(raw)
}

func (m *Machine) callFunction(fn int, args []value, names []string) error {
	def := &m.program.Functions[fn]
	if len(args) != len(def.Params) {
		return fmt.Errorf("%s expects %d arguments", def.Name, len(def.Params))
	}
	ordered := make([]value, len(args))
	pos := len(args) - len(names)
	copy(ordered, args[:pos])
	if len(names) > 0 {
		index := make(map[string]int, len(names))
		for i, k := range def.Params[pos:] {
			index[k] = pos + i
		}
		for i, name := range names {
			j, ok := index[name]
			if !ok {
				return fmt.Errorf("unexpected or repeated argument %q", name)
			}
			delete(index, name)
			ordered[j] = args[pos+i]
		}
	}
	if !def.Async {
		return m.enter(fn, ordered)
	}
	v, err := m.allocate(&object{Kind: "coroutine", Function: fn, Items: ordered})
	if err != nil {
		return err
	}
	return m.push(v)
}

func (m *Machine) await(v value, event *Event) error {
	if v.Kind != "coroutine" && v.Kind != "toolcall" {
		return errors.New("expected an awaitable")
	}
	o := m.obj(v)
	if o.Used {
		return errors.New("cannot reuse awaited coroutine")
	}
	o.Used = true
	if v.Kind == "toolcall" {
		call, err := m.exportCall(o)
		if err != nil {
			return err
		}
		m.Waiting = v.Ref
		event.Call = call
		return nil
	}
	return m.enter(o.Function, o.Items)
}

// Capture guest references now. The arguments cross the host boundary only
// at await, so mutations made before then are visible to the capability.
func (m *Machine) makeToolCall(name string, args []value, names []string) error {
	if name == "" {
		return errors.New("empty tool name")
	}
	var payload value
	var err error
	switch {
	case len(args) == len(names):
		payload, err = m.dictionary(nil)
		if err == nil {
			for i, key := range names {
				if err = m.setItem(payload, str(key), args[i]); err != nil {
					return err
				}
			}
		}
	case len(names) == 0:
		payload, err = m.sequence("list", args, 1)
	default:
		return errors.New("cannot mix positional and keyword tool arguments")
	}
	if err != nil {
		return err
	}
	v, err := m.allocate(&object{Kind: "toolcall", Items: []value{str(name), payload}})
	if err != nil {
		return err
	}
	return m.push(v)
}

func (m *Machine) exportCall(o *object) (*Call, error) {
	raw, err := m.export(o.Items[1])
	if err != nil {
		return nil, err
	}
	return &Call{Name: o.Items[0].S, Args: raw}, nil
}

func (m *Machine) construct(kind string, args []value) (value, error) {
	if len(args) > 1 {
		return value{}, fmt.Errorf("%s expects at most one argument", kind)
	}
	if kind == "dict" {
		if len(args) == 0 {
			return m.dictionary(nil)
		}
		if args[0].Kind != "dict" {
			return value{}, errors.New("dict expects a dictionary")
		}
		return m.dictionary(m.obj(args[0]).Items)
	}
	v, err := m.allocate(&object{Kind: kind})
	if err != nil || len(args) == 0 {
		return v, err
	}
	it, err := m.iterator(args[0])
	if err != nil {
		return value{}, err
	}
	for {
		next, ok, err := m.next(it)
		if err != nil || !ok {
			return v, err
		}
		if err = m.append(v, next); err != nil {
			return value{}, err
		}
	}
}

func (m *Machine) convert(name string, v value) (value, error) {
	switch name {
	case "iter":
		return m.iterator(v)
	case "next":
		x, ok, err := m.next(v)
		if !ok && err == nil {
			err = errors.New("iterator exhausted")
		}
		return x, err
	case "len":
		n, err := m.length(v)
		return integer(n), err
	case "bool":
		return boolean(m.truth(v)), nil
	case "str":
		s, err := m.print([]value{v, str("")}, []string{"end"})
		return str(s), err
	case "int":
		if v.isInt() {
			return integer(v.I), nil
		}
		if v.Kind == "float" && v.F >= math.MinInt64 && v.F < 1<<63 {
			return integer(int64(v.F)), nil
		}
		if v.Kind == "str" {
			i, err := strconv.ParseInt(strings.TrimSpace(v.S), 10, 64)
			if err == nil {
				return integer(i), nil
			}
		}
	case "float":
		if v.isInt() || v.Kind == "float" {
			return floating(v.number())
		}
		if v.Kind == "str" {
			x, err := strconv.ParseFloat(strings.TrimSpace(v.S), 64)
			if err == nil {
				return floating(x)
			}
		}
	}
	return value{}, fmt.Errorf("cannot convert %s to %s", v.Kind, name)
}
