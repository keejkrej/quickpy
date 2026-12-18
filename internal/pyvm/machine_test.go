package pyvm

import (
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/keejkrej/quickpy/internal/bytecode"
)

const testMemory = 1 << 20

func TestSuspendEveryInstruction(t *testing.T) {
	p, err := bytecode.Compile(`import quickpy
def bump(a, n):
    a[0] = a[0] + n
    return a[0]
async def work(a):
    for i in range(1, 4):
        print(bump(a, i))
    a.append(await quickpy.tools.read(count=a[0]))
    return a
async def main():
    d = quickpy.get_state()
    a = d["a"]
    b = await work(a)
    b[0] = b[0] + b[1]
    quickpy.set_state(d)
    a[0] = 100
    print(quickpy.get_state()["a"][0])
quickpy.run(main())
`)
	if err != nil {
		t.Fatal(err)
	}
	m, err := New(p, map[string]any{"a": []any{int64(1)}}, testMemory)
	if err != nil {
		t.Fatal(err)
	}
	text := ""
	count := 0
	for range 500 {
		if _, ok := m.State(); ok {
			t.Fatal("state exposed before completion")
		}
		event, err := m.Step()
		if err != nil {
			t.Fatal(err)
		}
		text += event.Text
		data, err := m.Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		used := m.used
		m, err = Restore(p, data, testMemory)
		if err != nil {
			t.Fatal(err)
		}
		if m.used != used {
			t.Fatalf("restore changed guest memory accounting: %d -> %d", used, m.used)
		}
		if event.Call != nil {
			count++
			want := &Call{"read", map[string]any{"count": int64(7)}}
			if !reflect.DeepEqual(event.Call, want) || !reflect.DeepEqual(m.Pending(), want) {
				t.Fatalf("call: %#v, restored %#v", event.Call, m.Pending())
			}
			if _, err = m.Step(); err == nil {
				t.Fatal("advanced past pending call")
			}
			if err = m.Resolve(int64(8)); err != nil {
				t.Fatal(err)
			}
			if err = m.Resolve(nil); err == nil {
				t.Fatal("resolved twice")
			}
		}
		if event.Done {
			v, ok := m.State()
			want := map[string]any{"a": []any{int64(15), int64(8)}}
			if !ok || !reflect.DeepEqual(v, want) || count != 1 || text != "2\n4\n7\n15\n" {
				t.Fatalf("state=%#v, written=%t, calls=%d, text=%q", v, ok, count, text)
			}
			return
		}
	}
	t.Fatal("did not terminate")
}

func start(t *testing.T, src string) *Machine {
	t.Helper()
	p, err := bytecode.Compile(src)
	if err != nil {
		t.Fatal(err)
	}
	m, err := New(p, nil, testMemory)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func runUntilBoundary(t *testing.T, m *Machine) Event {
	t.Helper()
	for range 2000 {
		ev, err := m.Step()
		if err != nil {
			t.Fatal(err)
		}
		if ev.Call != nil || ev.Done {
			return ev
		}
	}
	t.Fatal("no boundary")
	return Event{}
}

func TestToolsAndHostOwnership(t *testing.T) {
	m := start(t, `import quickpy
x = [1]
result = await quickpy.tools.add(x, 2)
quickpy.run(quickpy.tools.ping())
quickpy.set_state(None)
return [result, x, await quickpy.call("last", ok=True)]
`)
	ev := runUntilBoundary(t, m)
	want := &Call{"add", []any{[]any{int64(1)}, int64(2)}}
	if !reflect.DeepEqual(ev.Call, want) {
		t.Fatalf("positional arguments: %#v", ev.Call)
	}
	ev.Call.Args.([]any)[0].([]any)[0] = nil
	if !reflect.DeepEqual(m.Pending(), want) {
		t.Fatal("host mutated pending call")
	}
	cycle := map[string]any{}
	cycle["self"] = cycle
	before, err := m.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []any{cycle, math.Inf(1), math.NaN(), make([]any, testMemory/slotCost+1), "\xff"} {
		if err := m.Resolve(invalid); err == nil {
			t.Fatal("invalid result accepted")
		}
		after, err := m.Snapshot()
		if err != nil || !reflect.DeepEqual(before, after) {
			t.Fatalf("failed resolution changed machine: %v", err)
		}
	}
	host := map[string]any{"n": int64(3)}
	if err := m.Resolve(host); err != nil {
		t.Fatal(err)
	}
	host["n"] = nil
	if c := runUntilBoundary(t, m).Call; !reflect.DeepEqual(c, &Call{"ping", map[string]any{}}) {
		t.Fatalf("no arguments: %#v", c)
	}
	if err := m.Resolve(nil); err != nil {
		t.Fatal(err)
	}
	if c := runUntilBoundary(t, m).Call; !reflect.DeepEqual(c, &Call{"last", map[string]any{"ok": true}}) {
		t.Fatalf("keyword arguments: %#v", c)
	}
	if err := m.Resolve(float64(2)); err != nil {
		t.Fatal(err)
	}
	result := runUntilBoundary(t, m)
	if !result.Done || !reflect.DeepEqual(result.Value, []any{map[string]any{"n": int64(3)}, []any{int64(1)}, float64(2)}) {
		t.Fatalf("host boundary: %#v", result)
	}
	if s, ok := m.State(); !ok || s != nil {
		t.Fatalf("explicit null state: %v %v", s, ok)
	}
}

func TestRejectCorruptSnapshots(t *testing.T) {
	m := start(t, `import quickpy
def call(a):
    for i in range(3):
        return quickpy.run(quickpy.tools.echo(x=a))
return call([1])`)
	if runUntilBoundary(t, m).Call == nil {
		t.Fatal("expected tool call")
	}
	data, err := m.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(m.program, data, m.used-1); !errors.Is(err, ErrLimit) {
		t.Fatalf("restored over memory budget: %v", err)
	}
	if _, err := Restore(m.program, data[:len(data)-1], testMemory); err == nil {
		t.Fatal("accepted truncated data")
	}
	for _, tc := range []struct {
		name   string
		change func(*image)
	}{
		{"version", func(im *image) { im.Version++ }},
		{"terminal", func(im *image) { im.Done = true }},
		{"pc", func(im *image) { im.Frames[1].PC = -1 }},
		{"caller pc", func(im *image) { im.Frames[0].PC = 0 }},
		{"function", func(im *image) { im.Frames[1].Function = 99 }},
		{"stack", func(im *image) { im.Frames[1].Stack = nil }},
		{"nil frame", func(im *image) { im.Frames[1] = nil }},
		{"locals", func(im *image) { im.Frames[1].Locals = nil }},
		{"missing argument", func(im *image) { delete(im.Frames[1].Locals, "a") }},
		{"unknown builtin", func(im *image) { im.Frames[1].Locals["a"] = value{Kind: "builtin", S: "open"} }},
		{"wrong ref kind", func(im *image) { im.Frames[1].Locals["a"] = value{Kind: "dict", Ref: 1} }},
		{"dangling ref", func(im *image) { im.Heap[0].Items[0] = value{Kind: "list", Ref: 100} }},
		{"heap hole", func(im *image) { im.Heap[0] = nil }},
		{"invalid range", func(im *image) { im.Heap[1].Step = 0 }},
		{"iterator cursor", func(im *image) { im.Heap[2].Cursor = 4 }},
		{"invalid dict", func(im *image) { im.Heap[3].Items = im.Heap[3].Items[:1] }},
		{"pending ref", func(im *image) { im.Heap[im.Waiting-1].Items[1].Ref = 0 }},
		{"pending name", func(im *image) { im.Heap[im.Waiting-1].Items[0].S = "" }},
		{"pending shape", func(im *image) { im.Heap[im.Waiting-1].Items = nil }},
		{"missing start", func(im *image) { im.Heap[im.Waiting-1].Used = false }},
		{"missing pending", func(im *image) { im.Waiting = 0 }},
		{"wrong pending kind", func(im *image) { im.Waiting = 1 }},
		{"dangling pending", func(im *image) { im.Waiting = len(im.Heap) + 1 }},
		{"cyclic state", func(im *image) { im.Stored = value{Kind: "list", Ref: 1}; im.Heap[0].Items[0] = im.Stored }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var im image
			if err := json.Unmarshal(data, &im); err != nil {
				t.Fatal(err)
			}
			tc.change(&im)
			bad, err := json.Marshal(im)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Restore(m.program, bad, testMemory); err == nil {
				t.Fatal("restored corrupt image")
			}
		})
	}
}

func TestOperatorsAndIteration(t *testing.T) {
	m := start(t, `a, b = (5, -2)
letters = []
for ch in "🚲π":
    letters.append(ch)
d = {"x": 1, "z": 2}
d["y"] = 3
alias = d
alias["x"] = 5
return [
    a // b, a % b, b ** 3, 5 / 2, 1 << 10, 5 & 3,
    letters, letters[-1], len("🚲π"), list(d), d.get("x"),
    list(range(5, -2, -2)), 1 in range(5, -2, -2),
    9007199254740993 > 9007199254740992.0, d is alias,
    {"a": [1]} == {"a": [1]}, 1 < 3 < 5, True or missing
]`)
	out := runUntilBoundary(t, m)
	want := []any{int64(-3), int64(-1), int64(-8), 2.5, int64(1024), int64(1), []any{"🚲", "π"}, "π", int64(2), []any{"x", "z", "y"}, int64(5), []any{int64(5), int64(3), int64(1), int64(-1)}, true, true, true, true, true, true}
	if !reflect.DeepEqual(out.Value, want) {
		t.Fatalf("got %#v, want %#v", out.Value, want)
	}
}

func TestCyclesAndRuntimeErrors(t *testing.T) {
	for _, src := range []string{
		"a = []\na.append(a)\nreturn a",
		"import quickpy\na = {}\na['a'] = a\nquickpy.set_state(a)",
		"import quickpy\na = []\na.append(a)\nawait quickpy.tools.echo(a)",
		"import quickpy\nawait quickpy.tools.echo(1, x=2)",
		"return 1 / 0",
		"return open('x')",
		"return (1).__class__",
		"async def f(): return 1\nco = f()\nawait co\nawait co",
	} {
		t.Run(src, func(t *testing.T) {
			m := start(t, src)
			for range 100 {
				e, err := m.Step()
				if err != nil {
					if !strings.HasPrefix(err.Error(), "line ") {
						t.Fatal(err)
					}
					if _, ok := m.State(); ok {
						t.Fatal("state exposed on error")
					}
					if _, err := m.Snapshot(); err == nil {
						t.Fatal("snapshotted failed machine")
					}
					return
				}
				if e.Done || e.Call != nil {
					t.Fatalf("expected error, got event %#v", e)
				}
			}
			t.Fatal("no error")
		})
	}
}

func TestCheckpointPreservesNegativeZero(t *testing.T) {
	m := start(t, "x = -0.0\nreturn x")
	for range 3 {
		if _, err := m.Step(); err != nil {
			t.Fatal(err)
		}
	}
	b, err := m.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	m, err = Restore(m.program, b, testMemory)
	if err != nil {
		t.Fatal(err)
	}
	if !math.Signbit(runUntilBoundary(t, m).Value.(float64)) {
		t.Fatal("lost sign of zero")
	}
}

func TestCyclicHeapRoundTrip(t *testing.T) {
	m := start(t, `import quickpy
a = []
a.append(a)
await quickpy.tools.ping()
return a[0] is a`)
	if runUntilBoundary(t, m).Call == nil {
		t.Fatal("expected tool call")
	}
	data, err := m.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	m, err = Restore(m.program, data, testMemory)
	if err != nil {
		t.Fatal(err)
	}
	if err = m.Resolve(nil); err != nil {
		t.Fatal(err)
	}
	if ev := runUntilBoundary(t, m); !ev.Done || ev.Value != true {
		t.Fatalf("cyclic alias lost: %#v", ev)
	}
}

func TestHeapAndStackBounds(t *testing.T) {
	for _, src := range []string{"a = []\nwhile True:\n    a.append(1)", "return list(range(100000000000))"} {
		m, err := New(start(t, src).program, nil, 2048)
		if err != nil {
			t.Fatal(err)
		}
		for range 500 {
			_, err = m.Step()
			if err != nil {
				break
			}
		}
		if !errors.Is(err, ErrLimit) {
			t.Fatalf("%s: %v", src, err)
		}
	}
	p := &bytecode.Program{Functions: []bytecode.Function{{Code: make([]bytecode.Instruction, maxStack+1)}}}
	m, err := New(p, nil, testMemory)
	if err != nil {
		t.Fatal(err)
	}
	for range maxStack {
		if _, err = m.Step(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = m.Step(); !errors.Is(err, ErrLimit) {
		t.Fatalf("expected stack limit, got %v", err)
	}
}

func TestLocalShadowing(t *testing.T) {
	m := start(t, "x = 1\ndef read():\n    y = x\n    x = 2\n    return y\nreturn read()")
	for range 50 {
		event, err := m.Step()
		if err != nil && strings.Contains(err.Error(), "line 3") {
			return
		}
		if err != nil || event.Done {
			t.Fatalf("expected unbound local on line 3, got %#v %v", event, err)
		}
	}
	t.Fatal("did not terminate")
}

func TestResourceLimits(t *testing.T) {
	for _, src := range []string{
		`x = "a" * 999999999999`,
		`x = [0] * 999999999999`,
		`x = 5 ** 1000000000`,
		"def recurse():\n    return recurse()\nrecurse()\n",
		"a = [0]\nfor i in range(60):\n    a = [a, a]\nprint(a)\n",
	} {
		t.Run(src, func(t *testing.T) {
			p, err := bytecode.Compile(src)
			if err != nil {
				t.Fatal(err)
			}
			m, err := New(p, nil, testMemory)
			if err != nil {
				t.Fatal(err)
			}
			for range 5000 {
				e, err := m.Step()
				if err != nil || e.Done {
					if !errors.Is(err, ErrLimit) || !strings.Contains(err.Error(), "line") {
						t.Fatalf("expected limit with source line: %v", err)
					}
					return
				}
			}
			t.Fatal("did not reach limit")
		})
	}
}
