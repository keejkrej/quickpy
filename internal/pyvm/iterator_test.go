package pyvm

import (
	"reflect"
	"strings"
	"testing"
)

func TestMutableIteratorCheckpoints(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
		want []any
	}{
		{"exhausted list", `a = [1]
it = iter(a)
list(it)
a.append(2)
return list(it)`, []any{}},
		{"list still live after last yield", `a = [1]
it = iter(a)
next(it)
a.append(2)
return list(it)`, []any{int64(2)}},
		{"exhausted dict", `d = {"a": 1}
it = iter(d)
list(it)
d["b"] = 2
return list(it)`, []any{}},
		{"dict value change", `d = {"a": 1, "b": 2}
it = iter(d)
next(it)
d["b"] = 3
return [next(it), d["b"]]`, []any{"b", int64(3)}},
		{"dict size change", `d = {"a": 1}
it = iter(d)
next(it)
d["b"] = 2
return list(it)`, nil},
		{"empty dict size change", `d = {}
it = iter(d)
d["b"] = 2
return list(it)`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := start(t, tc.src)
			for range 100 {
				ev, err := m.Step()
				if err != nil {
					if tc.want == nil && strings.Contains(err.Error(), "dictionary changed size during iteration") {
						return
					}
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

func TestInvalidIteratorSnapshots(t *testing.T) {
	m := start(t, `import quickpy
d = iter({"one": 1, "two": 2})
next(d)
a = iter([1])
r = iter(range(3))
await quickpy.tools.pause()`)
	if runUntilBoundary(t, m).Call == nil {
		t.Fatal("expected suspended call")
	}
	for _, tc := range []struct {
		name   string
		local  string
		change func(*object)
	}{
		{"dict smaller than cursor", "d", func(o *object) { o.DictSize = 0 }},
		{"dict larger than source", "d", func(o *object) { o.DictSize = 3 }},
		{"premature dict exhaustion", "d", func(o *object) { o.Exhausted = true }},
		{"dict size on list", "a", func(o *object) { o.DictSize = 1 }},
		{"exhaustion on immutable range", "r", func(o *object) { o.Exhausted = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			copy := checkpoint(t, m)
			tc.change(copy.obj(copy.top().Locals[tc.local]))
			bad, err := copy.Snapshot()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Restore(m.program, bad, testMemory); err == nil {
				t.Fatal("accepted invalid iterator metadata")
			}
		})
	}
}
