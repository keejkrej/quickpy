// Package pyvm executes QuickPy bytecode one instruction at a time. All
// continuations are data: only the host can service a suspended tool call.
package pyvm

import (
	"errors"
	"fmt"
	"strconv"

	bc "github.com/keejkrej/quickpy/internal/bytecode"
)

var ErrLimit = errors.New("VM resource limit exceeded")

type Event struct {
	Done  bool
	Value any
	Text  string
	Call  *Call
}

type Call struct {
	Name string
	Args any
}

type frame struct {
	Function int
	PC       int
	Locals   map[string]value
	Stack    []value
}

// image is the entire durable execution state. References are one-based
// indices in Heap, including references between objects in a cycle.
type image struct {
	Version int
	Frames  []*frame
	Heap    []*object
	Stored  value
	Written bool
	Waiting int // heap ID of the started tool call awaiting a result, or zero
	Done    bool
	Result  value
}

type Machine struct {
	image
	program  *bc.Program
	bindings map[int]map[string]bool // derived from bytecode, never serialized
	limit    int64
	used     int64
	failed   error
}

func New(program *bc.Program, initial any, maxMemory int64) (*Machine, error) {
	m := &Machine{program: program, limit: memoryLimit(maxMemory)}
	if program == nil || len(program.Functions) == 0 || len(program.Functions[0].Code) == 0 {
		return nil, errors.New("missing module")
	}
	m.Version = version
	if err := m.enter(0, nil); err != nil {
		return nil, err
	}
	v, err := m.importValue(initial)
	if err != nil {
		return nil, err
	}
	if err = m.charge(v.cost()); err != nil {
		return nil, err
	}
	m.Stored = v
	return m, nil
}

func (m *Machine) State() (any, bool) {
	if !m.Written || len(m.Frames) != 0 || m.failed != nil {
		return nil, false
	}
	v, err := m.export(m.Stored)
	return v, err == nil
}

func (m *Machine) Pending() *Call {
	if m.Waiting == 0 {
		return nil
	}
	// Validated when the request was made or restored. Give the host a
	// detached copy so a handler cannot change guest memory.
	call, _ := m.exportCall(m.Heap[m.Waiting-1])
	return call
}

// Resolve fills the result slot of the suspended Await or run. An invalid host
// value leaves the request intact and can be retried.
func (m *Machine) Resolve(input any) error {
	if m.Waiting == 0 {
		return errors.New("no pending tool call")
	}
	used, n := m.used, len(m.Heap)
	o := m.Heap[m.Waiting-1]
	m.used -= o.Items[0].cost() + o.Items[1].cost()
	v, err := m.importValue(input)
	if err == nil {
		err = m.push(v)
	}
	if err != nil {
		clear(m.Heap[n:])
		m.Heap = m.Heap[:n]
		m.used = used
		return fmt.Errorf("tool %s result: %w", o.Items[0].S, err)
	}
	o.Items = nil // keep the consumed object for aliases, without its arguments
	m.Waiting = 0
	return nil
}

func (m *Machine) top() *frame { return m.Frames[len(m.Frames)-1] }

// Assignment anywhere in a function makes a name local throughout that
// function, even on a branch that has not executed yet.
func (m *Machine) localNames(fn int) map[string]bool {
	if m.bindings == nil {
		m.bindings = make(map[int]map[string]bool)
	}
	if names := m.bindings[fn]; names != nil {
		return names
	}
	def := &m.program.Functions[fn]
	names := make(map[string]bool)
	for _, k := range def.Params {
		names[k] = true
	}
	for _, in := range def.Code {
		if in.Op == bc.Store {
			names[in.Text] = true
		}
	}
	m.bindings[fn] = names
	return names
}

func (m *Machine) enter(fn int, args []value) error {
	if len(m.Frames) >= maxFrames {
		return fmt.Errorf("%w: call depth", ErrLimit)
	}
	if err := m.charge(frameCost); err != nil {
		return err
	}
	f := &frame{Function: fn, Locals: make(map[string]value)}
	m.Frames = append(m.Frames, f)
	for i, arg := range args {
		if err := m.store(m.program.Functions[fn].Params[i], arg); err != nil {
			return err
		}
	}
	return nil
}

func (m *Machine) store(name string, v value) error {
	locals := m.top().Locals
	if old, ok := locals[name]; ok {
		m.used -= localCost(name, old)
	}
	if err := m.charge(localCost(name, v)); err != nil {
		return err
	}
	locals[name] = v
	return nil
}

func (m *Machine) push(v value) error {
	f := m.top()
	if len(f.Stack) >= maxStack {
		return fmt.Errorf("%w: operand stack", ErrLimit)
	}
	if err := m.charge(v.cost()); err != nil {
		return err
	}
	f.Stack = append(f.Stack, v)
	return nil
}

// take returns an ephemeral slice valid until the next push in this frame.
func (m *Machine) take(n int) []value {
	f := m.top()
	start := len(f.Stack) - n
	items := f.Stack[start:]
	f.Stack = f.Stack[:start]
	for _, v := range items {
		m.used -= v.cost()
	}
	return items
}

func (m *Machine) pop() value { return m.take(1)[0] }

// Step never runs another guest instruction recursively. PC points at the
// next instruction even when a callee or the host owns the missing result.
func (m *Machine) Step() (Event, error) {
	if m.failed != nil {
		return Event{}, m.failed
	}
	if m.Waiting != 0 {
		return Event{}, errors.New("waiting for tool result")
	}
	if len(m.Frames) == 0 {
		return Event{}, errors.New("execution already completed")
	}
	f := m.top()
	fn := &m.program.Functions[f.Function]
	if f.PC < 0 || f.PC >= len(fn.Code) {
		return Event{}, errors.New("invalid program counter")
	}
	in := fn.Code[f.PC]
	f.PC++
	var event Event
	previous := f.Stack
	err := m.execute(f, in, &event)
	// A paused frame can live indefinitely. Release any popped string data
	// still retained by the backing array after the instruction consumes it.
	if len(f.Stack) < len(previous) {
		clear(previous[len(f.Stack):])
	}
	if err != nil {
		m.failed = fmt.Errorf("line %d in %s: %w", in.Line, fn.Name, err)
		return Event{}, m.failed
	}
	return event, nil
}

func (m *Machine) execute(f *frame, in bc.Instruction, event *Event) error {
	need, _, err := stackEffect(in)
	if err != nil {
		return err
	}
	if len(f.Stack) < need {
		return errors.New("operand stack underflow")
	}
	n, name := in.Arg, in.Text
	var v value
	switch in.Op {
	case bc.None:
	case bc.True, bc.False:
		v = boolean(in.Op == bc.True)
	case bc.Int:
		i, e := strconv.ParseInt(name, 10, 64)
		if e != nil {
			return fmt.Errorf("%w: integer outside int64", ErrLimit)
		}
		v = integer(i)
	case bc.Float:
		x, e := strconv.ParseFloat(name, 64)
		if e != nil {
			return errors.New("invalid float")
		}
		v, err = floating(x)
	case bc.String:
		v = str(name)
	case bc.Load:
		var ok bool
		v, ok = f.Locals[name]
		if !ok && f.Function != 0 {
			if m.localNames(f.Function)[name] {
				return fmt.Errorf("local %q used before assignment", name)
			}
			v, ok = m.Frames[0].Locals[name]
		}
		if !ok {
			if !builtin(name) {
				return fmt.Errorf("name %q is not defined", name)
			}
			v = value{Kind: "builtin", S: name}
		}
	case bc.Store:
		return m.store(name, m.pop())
	case bc.Pop:
		m.pop()
		return nil
	case bc.Dup:
		v = f.Stack[len(f.Stack)-1]
	case bc.List, bc.Tuple:
		kind := "list"
		if in.Op == bc.Tuple {
			kind = "tuple"
		}
		v, err = m.sequence(kind, m.take(n), 1)
	case bc.Dict:
		v, err = m.dictionary(m.take(2 * n))
	case bc.GetItem:
		a := m.take(2)
		v, err = m.item(a[0], a[1])
	case bc.SetItem:
		a := m.take(3)
		return m.setItem(a[1], a[2], a[0])
	case bc.Attr:
		v, err = attribute(m.pop(), name)
	case bc.Unary:
		v, err = m.unary(name, m.pop())
	case bc.Binary, bc.InPlace, bc.Compare:
		a := m.take(2)
		switch in.Op {
		case bc.Compare:
			v, err = m.compare(name, a[0], a[1])
		case bc.InPlace:
			v, err = m.inPlace(name, a[0], a[1])
		default:
			v, err = m.binary(name, a[0], a[1])
		}
	case bc.Jump:
		f.PC = n
		return nil
	case bc.JumpTrue, bc.JumpFalse:
		if m.truth(m.pop()) == (in.Op == bc.JumpTrue) {
			f.PC = n
		}
		return nil
	case bc.Iter:
		v, err = m.iterator(m.pop())
	case bc.Next:
		var ok bool
		v, ok, err = m.next(f.Stack[len(f.Stack)-1])
		if err == nil && !ok {
			m.pop()
			f.PC = n
			return nil
		}
	case bc.Unpack:
		return m.unpack(m.pop(), n)
	case bc.FunctionRef:
		if n <= 0 || n >= len(m.program.Functions) {
			return errors.New("invalid function")
		}
		v = value{Kind: "function", I: int64(n)}
	case bc.Call:
		a := m.take(n + 1)
		return m.call(a[0], a[1:], in.Names, event)
	case bc.Await:
		return m.await(m.pop(), event)
	case bc.Return:
		v = m.pop()
		m.used -= f.cost()
		m.Frames[len(m.Frames)-1] = nil
		m.Frames = m.Frames[:len(m.Frames)-1]
		if len(m.Frames) == 0 {
			if err := m.charge(v.cost()); err != nil {
				return err
			}
			m.Result = v
			m.Done = true
			event.Done = true
			event.Value, err = m.export(v)
			return err
		}
	case bc.Import:
		if name != "quickpy" && name != "asyncio" {
			return fmt.Errorf("import of %q is not allowed", name)
		}
		v = value{Kind: "module", S: name}
	default:
		return errors.New("unknown instruction")
	}
	if err != nil {
		return err
	}
	return m.push(v)
}
