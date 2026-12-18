package quickpy

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"unicode/utf8"
)

const maxValueDepth = 64

var errValueSize = errors.New("value exceeds size limit")

// validateValue enforces the public JSON-like value model.
func validateValue(v Value, depth int) error {
	budget := valueBudget{nodes: 1 << 20, bytes: math.MaxInt}
	return budget.check(v, depth)
}

// Charge the encoded JSON size while validating the tree. Never allocate a
// serialized copy of an oversized guest value just to measure it.
type valueBudget struct {
	nodes int
	bytes int
}

func (b *valueBudget) spend(n int) error {
	if n > b.bytes {
		return errValueSize
	}
	b.bytes -= n
	return nil
}

func (b *valueBudget) stringSize(s string) error {
	if b.spend(2) != nil || b.spend(len(s)) != nil {
		return errValueSize
	}
	if !utf8.ValidString(s) {
		return fmt.Errorf("invalid UTF-8 string")
	}
	// Match encoding/json's short escapes, control characters, HTML escapes
	// and JavaScript line separators. The original UTF-8 bytes are paid above.
	for _, r := range s {
		switch r {
		case '"', '\\', '\b', '\f', '\n', '\r', '\t':
			b.bytes--
		case '\u2028', '\u2029':
			b.bytes -= 3
		default:
			if r < 0x20 || r == '<' || r == '>' || r == '&' {
				b.bytes -= 5
			}
		}
		if b.bytes < 0 {
			return errValueSize
		}
	}
	return nil
}

func (b *valueBudget) check(v Value, depth int) error {
	b.nodes--
	if b.nodes < 0 {
		return fmt.Errorf("value has too many nodes")
	}
	if depth > maxValueDepth {
		return fmt.Errorf("value depth exceeds %d", maxValueDepth)
	}
	switch x := v.(type) {
	case nil:
		return b.spend(4)
	case bool:
		return b.spend(len(strconv.FormatBool(x)))
	case int64:
		var buf [20]byte
		return b.spend(len(strconv.AppendInt(buf[:0], x, 10)))
	case string:
		return b.stringSize(x)
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return fmt.Errorf("non-finite float")
		}
		// Delegate exponent formatting to the encoder for this scalar only.
		encoded, err := json.Marshal(x)
		if err != nil {
			return err
		}
		return b.spend(len(encoded))
	case []any:
		if x == nil {
			return b.spend(4)
		}
		if err := b.spend(2 + max(0, len(x)-1)); err != nil { // brackets and commas
			return err
		}
		for i, e := range x {
			if err := b.check(e, depth+1); err != nil {
				return fmt.Errorf("[%d]: %w", i, err)
			}
		}
		return nil
	case map[string]any:
		if x == nil {
			return b.spend(4)
		}
		if err := b.spend(2 + len(x) + max(0, len(x)-1)); err != nil { // braces, colons, commas
			return err
		}
		for k, e := range x {
			if err := b.stringSize(k); err != nil {
				return err
			}
			if err := b.check(e, depth+1); err != nil {
				return fmt.Errorf("[%q]: %w", clipUTF8(k, 128), err)
			}
		}
		return nil
	default:
		return fmt.Errorf("unsupported value type %T", v)
	}
}

// cloneValue copies a validated JSON-like tree across an ownership boundary.
// Typed nil containers encode as JSON null, distinct from empty containers.
func cloneValue(v Value) Value {
	return cloneValueTree(v, false)
}

// The legacy WASM encoder treats typed nil slices and maps as [] and {}.
func cloneValueTree(v Value, nilContainersAsEmpty bool) Value {
	switch x := v.(type) {
	case []any:
		if x == nil && !nilContainersAsEmpty {
			return nil
		}
		out := make([]any, len(x))
		for i, child := range x {
			out[i] = cloneValueTree(child, nilContainersAsEmpty)
		}
		return out
	case map[string]any:
		if x == nil && !nilContainersAsEmpty {
			return nil
		}
		out := make(map[string]any, len(x))
		for k, child := range x {
			out[k] = cloneValueTree(child, nilContainersAsEmpty)
		}
		return out
	default:
		return v
	}
}

// stateSize returns the encoded size of a committed state value.
func stateSize(v Value) (int, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return 0, err
	}
	return len(b), nil
}
