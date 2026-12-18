package pyvm

import (
	"math"
	"reflect"
	"testing"
)

func TestFloatDivMod(t *testing.T) {
	m := start(t, `return [
    1.0 // 0.1, 1.0 % 0.1,
    -1.0 // 0.1, -1.0 % 0.1,
    3.5 // -2, 3.5 % -2,
    0.0 // -1, -0.0 // 2, -0.0 // -2,
    4.0 % -2, -4.0 % 2, -0.0 % 2, 0.0 % -2
]`)
	out := runUntilBoundary(t, m).Value.([]any)
	negZero := math.Copysign(0, -1)
	want := []float64{9, 0.09999999999999995, -10, 5.551115123125783e-17, -2, -0.5,
		negZero, negZero, 0, negZero, 0, 0, negZero}
	if len(out) != len(want) {
		t.Fatalf("got %#v", out)
	}
	for i, x := range want {
		got, ok := out[i].(float64)
		if !ok || math.Float64bits(got) != math.Float64bits(x) {
			t.Errorf("index %d: got %#v, want %v", i, out[i], x)
		}
	}
}

func TestRangeEquality(t *testing.T) {
	m := start(t, `return [
    range(3) == range(3),
    range(0) == range(100, 101, -5),
    range(7, 8) == range(7, 0, -9),
    range(7, 8) != range(6, 7),
    range(1, 10, 2) == range(1, 11, 2),
    range(0, 4, 2) != range(0, 6, 3),
    range(3) != range(4),
    range(3) != [0, 1, 2],
    [range(1000000000000)] == [range(0, 1000000000000, 1)]
]`)
	want := []any{true, true, true, true, true, true, true, true, true}
	if got := runUntilBoundary(t, m).Value; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v", got)
	}
}

func TestBooleanBitwiseTypes(t *testing.T) {
	m := start(t, `return [
    True & True, True & False, False | True, False | False,
    True ^ True, False ^ True, True & 1, 2 | True, True ^ 1, True + True
]`)
	want := []any{true, false, true, false, false, true, int64(1), int64(3), int64(0), int64(2)}
	if got := runUntilBoundary(t, m).Value; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}
