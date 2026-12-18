package pyvm

import (
	"errors"
	"reflect"
	"testing"
)

func TestInPlaceAcrossCheckpoints(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
		want any
	}{
		{"name", `a = []
b = a
a += [1]
a *= 2
return [a is b, b]`, []any{true, []any{int64(1), int64(1)}}},
		{"indexed", `a = [1]
b = {"items": a}
c = [a]
b["items"] += (2, 3)
c[0] *= 2
return [a is b["items"], a is c[0], a]`, []any{true, true, []any{int64(1), int64(2), int64(3), int64(1), int64(2), int64(3)}}},
		{"self", `a = []
a.append(a)
b = a
a += a
a *= 3
return [len(b), a is b, b[1] is a, b[5] is a]`, []any{int64(6), true, true, true}},
		{"shrink", `a = [1, 2]
b = a
for x in a:
    a *= 0
    break
a += range(3)
a *= -1
a *= 9223372036854775807
return [a is b, b]`, []any{true, []any{}}},
		{"shrunken iterator", `a = [1, 2, 3]
it = iter(a)
next(it)
next(it)
a *= 0
a += [4, 5, 6]
return list(it)`, []any{int64(6)}},
		{"fallback", `x = [10]
x[0] -= 3
y = "ab"
y *= 2
z = (1,)
z += (2,)
return [x, y, z]`, []any{[]any{int64(7)}, "abab", []any{int64(1), int64(2)}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := start(t, tc.src)
			for range 200 {
				ev, err := m.Step()
				if err != nil {
					t.Fatal(err)
				}
				m = checkpoint(t, m)
				if ev.Done {
					if !reflect.DeepEqual(ev.Value, tc.want) {
						t.Fatalf("got %#v, want %#v", ev.Value, tc.want)
					}
					return
				}
			}
			t.Fatal("did not terminate")
		})
	}
}

func TestInPlaceLimits(t *testing.T) {
	for _, tc := range []struct {
		src    string
		memory int64
	}{
		{"a = [1]\na *= 9223372036854775807", maxMemory},
		{"a = [1]\na *= 262145", maxMemory},
		{"a = [1]\na += range(262144)", maxMemory},
		{"a = ['x' * 500]\na *= 4", 2048},
		{"a = ['x' * 500]\na += a", 1536},
		{"a = [1]\na += iter(a)", 2048},
	} {
		t.Run(tc.src, func(t *testing.T) {
			m, err := New(start(t, tc.src).program, nil, tc.memory)
			if err != nil {
				t.Fatal(err)
			}
			for range 50 {
				var ev Event
				ev, err = m.Step()
				if err != nil || ev.Done {
					break
				}
			}
			if !errors.Is(err, ErrLimit) {
				t.Fatalf("expected limit, got %v", err)
			}
		})
	}
}

func TestShrunkListIteratorCursorStillBounded(t *testing.T) {
	m := start(t, `import quickpy
a = [1]
it = iter(a)
next(it)
a *= 0
await quickpy.tools.pause()`)
	if ev := runUntilBoundary(t, m); ev.Call == nil {
		t.Fatal("expected suspended call")
	}
	m = checkpoint(t, m)
	m.obj(m.top().Locals["it"]).Cursor = maxItems + 1
	data, err := m.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(m.program, data, testMemory); err == nil {
		t.Fatal("accepted impossible list iterator cursor")
	}
}

func TestInPlaceReclaimsSlots(t *testing.T) {
	m, err := New(start(t, `a = ["x" * 100]
b = a
a *= 10
a *= 0
a.append("y" * 100)
a *= 10
return len(b)`).program, nil, 2800)
	if err != nil {
		t.Fatal(err)
	}
	if got := runUntilBoundary(t, m); !got.Done || got.Value != int64(10) {
		t.Fatalf("expected reclaimed memory and ten items, got %#v", got)
	}
}
