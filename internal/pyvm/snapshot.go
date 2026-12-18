package pyvm

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"unicode/utf8"

	bc "github.com/keejkrej/quickpy/internal/bytecode"
)

const (
	version     = 3
	maxSnapshot = 16 << 20
)

var errInvalid = errors.New("invalid VM snapshot")

// Snapshot contains only data. The SDK binds it to the program and signs the
// envelope. Restore still validates the image independently before use.
func (m *Machine) Snapshot() ([]byte, error) {
	if m.failed != nil {
		return nil, m.failed
	}
	// Escaping can expand guest strings sixfold. Prevent an oversized
	// temporary encoding before checking the exact wire size below.
	if m.used > maxSnapshot/6 && !m.stringsFit() {
		return nil, fmt.Errorf("%w: snapshot size", ErrLimit)
	}
	data, err := json.Marshal(m.image)
	if len(data) > maxSnapshot {
		return nil, fmt.Errorf("%w: snapshot size", ErrLimit)
	}
	return data, err
}

func (m *Machine) stringsFit() bool {
	left := maxSnapshot
	count := func(s string) {
		left -= len(s)
		if left < 0 {
			return
		}
		for _, r := range s {
			switch r {
			case '\\', '"', '\n', '\r', '\b', '\t', '\f':
				left--
			case '\u2028', '\u2029':
				left -= 3
			default:
				if r < 32 || r == '<' || r == '>' || r == '&' {
					left -= 5
				}
			}
		}
	}
	count(m.Stored.S)
	count(m.Result.S)
	for _, f := range m.Frames {
		for k, v := range f.Locals {
			count(k)
			count(v.S)
		}
		for _, v := range f.Stack {
			count(v.S)
		}
	}
	for _, o := range m.Heap {
		for _, v := range o.Items {
			count(v.S)
		}
	}
	return left >= 0
}

func Restore(program *bc.Program, data []byte, maxMemory int64) (*Machine, error) {
	if program == nil || len(program.Functions) == 0 {
		return nil, errInvalid
	}
	m := &Machine{program: program, limit: memoryLimit(maxMemory)}
	if len(data) > maxSnapshot || m.limit <= 0 || int64(len(data)) > 6*m.limit+512 {
		return nil, fmt.Errorf("%w: snapshot size", ErrLimit)
	}
	// Bound expansion of hostile arrays of empty objects before allocating
	// Go structs. Each array entry in a valid image costs at least one slot.
	if !json.Valid(data) {
		return nil, errInvalid
	}
	if !boundedArrays(data, m.limit) {
		return nil, fmt.Errorf("%w: snapshot elements", ErrLimit)
	}
	if err := json.Unmarshal(data, &m.image); err != nil || m.Version != version {
		return nil, errInvalid
	}
	// Require our own encoding, rejecting unknown, duplicate, and missing
	// fields, invalid Unicode, and non-canonical representations.
	canonical, err := json.Marshal(m.image)
	if err != nil || !bytes.Equal(canonical, data) {
		return nil, errInvalid
	}
	if err := m.validate(); err != nil {
		return nil, err
	}
	return m, nil
}

func boundedArrays(data []byte, memory int64) bool {
	var nesting []byte
	inString := false
	budget := memory / slotCost
	for i := 0; i < len(data); i++ {
		b := data[i]
		if inString {
			if b == '\\' {
				i++
			} else if b == '"' {
				inString = false
			}
			continue
		}
		switch b {
		case '"':
			inString = true
		case '[', '{':
			nesting = append(nesting, b)
		case ']', '}':
			nesting = nesting[:len(nesting)-1]
		case ',':
			if nesting[len(nesting)-1] == '[' {
				budget--
				if budget < 0 {
					return false
				}
			}
		}
	}
	return true
}

func (m *Machine) validate() error {
	if len(m.Heap) > maxItems || len(m.Frames) > maxFrames {
		return ErrLimit
	}
	if m.Done != (len(m.Frames) == 0) || m.Done && m.Waiting != 0 || !m.Done && m.Result != (value{}) {
		return errInvalid
	}
	if m.Waiting < 0 || m.Waiting > len(m.Heap) {
		return errInvalid
	}
	for i, o := range m.Heap {
		if o == nil {
			return errInvalid
		}
		if len(o.Items) > maxItems {
			return ErrLimit
		}
		if err := m.charge(o.cost()); err != nil {
			return err
		}
		if !m.validObject(o, m.Waiting == i+1) {
			return errInvalid
		}
	}
	if err := m.validateFrames(); err != nil {
		return err
	}
	if err := m.charge(m.Stored.cost()); err != nil {
		return err
	}
	roots := []value{m.Stored}
	if m.Done {
		if err := m.charge(m.Result.cost()); err != nil {
			return err
		}
		roots = append(roots, m.Result)
	}
	if m.Waiting != 0 {
		roots = append(roots, m.Heap[m.Waiting-1].Items[1])
	}
	for _, v := range roots {
		if !m.validValue(v) {
			return errInvalid
		}
		if _, err := m.export(v); err != nil {
			return fmt.Errorf("%w: %w", errInvalid, err)
		}
	}
	return nil
}

func (m *Machine) validValue(v value) bool {
	switch v.Kind {
	case "":
		return v == (value{})
	case "int":
		return v == integer(v.I)
	case "bool":
		return v == boolean(v.I != 0)
	case "float":
		x, err := floating(v.F)
		return err == nil && x == v
	case "str":
		return v == str(v.S)
	case "function":
		return v.I > 0 && v.I < int64(len(m.program.Functions)) && v == (value{Kind: "function", I: v.I})
	case "module", "builtin", "api", "tool", "tools":
		if v != (value{Kind: v.Kind, S: v.S}) {
			return false
		}
		switch v.Kind {
		case "module":
			return v.S == "quickpy" || v.S == "asyncio"
		case "builtin":
			return builtin(v.S)
		case "api":
			api, err := attribute(value{Kind: "module", S: "quickpy"}, v.S)
			return err == nil && api == v
		case "tool":
			return v.S != ""
		case "tools":
			return v.S == ""
		}
	case "list", "tuple", "dict", "iterator", "range", "coroutine", "toolcall", "method":
		if v.Ref <= 0 || v.Ref > len(m.Heap) || m.obj(v) == nil {
			return false
		}
		target := value{Kind: m.obj(v).Kind, Ref: v.Ref}
		if v.Kind == "method" {
			method, err := attribute(target, v.S)
			return err == nil && method == v
		}
		return v == target
	}
	return false
}

func (m *Machine) validObject(o *object, pending bool) bool {
	if pending && (o.Kind != "toolcall" || !o.Used) {
		return false
	}
	for _, v := range o.Items {
		if !m.validValue(v) {
			return false
		}
	}
	if o.Kind != "range" && (o.Start != 0 || o.Step != 0 || o.Size != 0) ||
		o.Kind != "iterator" && (o.Cursor != 0 || o.DictSize != 0 || o.Exhausted) ||
		o.Kind != "coroutine" && o.Function != 0 ||
		o.Kind != "coroutine" && o.Kind != "toolcall" && o.Used {
		return false
	}
	switch o.Kind {
	case "list", "tuple":
		return true
	case "dict":
		if len(o.Items)%2 != 0 {
			return false
		}
		o.index = make(map[value]int)
		for i := 0; i < len(o.Items); i += 2 {
			k, err := dictKey(o.Items[i])
			if err != nil || o.index[k] != 0 {
				return false
			}
			o.index[k] = i + 1
		}
		return true
	case "range":
		if len(o.Items) != 0 || o.Step == 0 || o.Size < 0 {
			return false
		}
		if o.Size == 0 {
			return true
		}
		if o.Step > 0 {
			return uint64(o.Size-1) <= (uint64(math.MaxInt64)-uint64(o.Start))/uint64(o.Step)
		}
		return uint64(o.Size-1) <= (uint64(o.Start)-(1<<63))/-uint64(o.Step)
	case "iterator":
		if len(o.Items) != 1 || o.Cursor < 0 || !iterable(o.Items[0]) {
			return false
		}
		src := o.Items[0]
		if src.Kind == "dict" {
			// Dictionaries can grow between steps. Keep the saved size so
			// the next read detects the change, unless already exhausted.
			n := int64(len(m.obj(src).Items) / 2)
			return o.Cursor <= o.DictSize && o.DictSize <= n &&
				(!o.Exhausted || o.Cursor == o.DictSize)
		}
		if o.DictSize != 0 || o.Exhausted && src.Kind != "list" {
			return false
		}
		if src.Kind == "str" {
			return o.Cursor == int64(len(src.S)) || o.Cursor < int64(len(src.S)) && utf8.RuneStart(src.S[o.Cursor])
		}
		if src.Kind == "list" {
			// A list may have shrunk after advancing the iterator. Keep the
			// original cursor in case it grows again before the next step.
			return o.Cursor <= maxItems
		}
		n, err := m.length(src)
		return err == nil && o.Cursor <= n
	case "coroutine":
		if o.Function <= 0 || o.Function >= len(m.program.Functions) {
			return false
		}
		fn := m.program.Functions[o.Function]
		return fn.Async && len(fn.Params) == len(o.Items)
	case "toolcall":
		// Fresh and pending calls hold the captured arguments. Only the
		// pending one has started; resolved calls retain only the used bit.
		if o.Used && !pending {
			return len(o.Items) == 0
		}
		return len(o.Items) == 2 && o.Items[0].Kind == "str" && o.Items[0].S != "" &&
			(o.Items[1].Kind == "dict" || o.Items[1].Kind == "list")
	}
	return false
}

func (m *Machine) validateFrames() error {
	depths := make(map[int][]int)
	for i, f := range m.Frames {
		if f == nil || f.Function < 0 || f.Function >= len(m.program.Functions) || (i == 0) != (f.Function == 0) || f.Locals == nil {
			return errInvalid
		}
		if len(f.Stack) > maxStack {
			return ErrLimit
		}
		if err := m.charge(f.cost()); err != nil {
			return err
		}
		fn := &m.program.Functions[f.Function]
		if f.PC < 0 || f.PC >= len(fn.Code) {
			return errInvalid
		}
		if depths[f.Function] == nil {
			d, err := stackDepths(fn.Code)
			if err != nil {
				return err
			}
			depths[f.Function] = d
		}
		height := len(f.Stack)
		if i+1 < len(m.Frames) || m.Waiting != 0 {
			if f.PC == 0 {
				return errInvalid
			}
			prev := fn.Code[f.PC-1]
			if prev.Op != bc.Call && prev.Op != bc.Await {
				return errInvalid
			}
			// A tool can park a Call instruction only through run(awaitable).
			if i+1 == len(m.Frames) && prev.Op == bc.Call && (prev.Arg != 1 || len(prev.Names) != 0) {
				return errInvalid
			}
			// A suspended callee or tool will supply one result.
			height++
		}
		if depths[f.Function][f.PC] != height {
			return errInvalid
		}
		for _, k := range fn.Params {
			if _, ok := f.Locals[k]; !ok {
				return errInvalid
			}
		}
		names := m.localNames(f.Function)
		for k, v := range f.Locals {
			if !names[k] || !m.validValue(v) {
				return errInvalid
			}
		}
		for _, v := range f.Stack {
			if !m.validValue(v) {
				return errInvalid
			}
		}
	}
	return nil
}

// Compute reachable stack heights without executing the program. Next has
// distinct heights for its fallthrough and exhaustion edges.
func stackDepths(code []bc.Instruction) ([]int, error) {
	depth := make([]int, len(code))
	for i := range depth {
		depth[i] = -1
	}
	var todo []int
	visit := func(pc, h int) bool {
		if pc < 0 || pc >= len(code) {
			return false
		}
		if depth[pc] == -1 {
			depth[pc] = h
			todo = append(todo, pc)
		}
		return depth[pc] == h
	}
	visit(0, 0)
	for len(todo) > 0 {
		pc := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		in := code[pc]
		pop, push, err := stackEffect(in)
		if err != nil || depth[pc] < pop {
			return nil, errInvalid
		}
		h := depth[pc] - pop + push
		switch in.Op {
		case bc.Return:
			continue
		case bc.Jump, bc.JumpTrue, bc.JumpFalse:
			if !visit(in.Arg, h) {
				return nil, errInvalid
			}
			if in.Op == bc.Jump {
				continue
			}
		case bc.Next:
			if !visit(in.Arg, h-2) {
				return nil, errInvalid
			}
		}
		if !visit(pc+1, h) {
			return nil, errInvalid
		}
	}
	return depth, nil
}

func stackEffect(in bc.Instruction) (pop, push int, err error) {
	n := in.Arg
	switch in.Op {
	case bc.None, bc.True, bc.False, bc.Int, bc.Float, bc.String, bc.Load, bc.Import, bc.FunctionRef:
		return 0, 1, nil
	case bc.Store, bc.Pop, bc.Return, bc.JumpTrue, bc.JumpFalse:
		return 1, 0, nil
	case bc.Dup, bc.Next:
		return 1, 2, nil
	case bc.GetItem, bc.Binary, bc.InPlace, bc.Compare:
		return 2, 1, nil
	case bc.SetItem:
		return 3, 0, nil
	case bc.Attr, bc.Unary, bc.Iter, bc.Await:
		return 1, 1, nil
	case bc.Jump:
		return 0, 0, nil
	case bc.List, bc.Tuple, bc.Dict, bc.Unpack, bc.Call:
		if n < 0 || n > maxStack {
			return 0, 0, ErrLimit
		}
		switch in.Op {
		case bc.Dict:
			return 2 * n, 1, nil
		case bc.Unpack:
			return 1, n, nil
		case bc.Call:
			if len(in.Names) > n {
				return 0, 0, errors.New("invalid call arity")
			}
			return n + 1, 1, nil
		default:
			return n, 1, nil
		}
	}
	return 0, 0, errors.New("unknown instruction")
}
