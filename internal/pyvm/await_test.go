package pyvm

import (
	"reflect"
	"strings"
	"testing"
)

func checkpoint(t *testing.T, m *Machine) *Machine {
	t.Helper()
	data, err := m.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	restored, err := Restore(m.program, data, testMemory)
	if err != nil {
		t.Fatal(err)
	}
	if restored.used != m.used {
		t.Fatalf("restore changed guest memory accounting: %d -> %d", m.used, restored.used)
	}
	return restored
}

func TestUnawaitedToolsNeverStart(t *testing.T) {
	m := start(t, `import quickpy
quickpy.tools.action()
job = quickpy.call("missing")
return 7`)
	if ev := runUntilBoundary(t, m); !ev.Done || ev.Value != int64(7) || ev.Call != nil || m.Pending() != nil {
		t.Fatalf("unawaited capability started: %#v", ev)
	}
}

func TestLazyToolAcrossCheckpoints(t *testing.T) {
	for _, expr := range []string{"await alias", "quickpy.run(alias)"} {
		t.Run(expr, func(t *testing.T) {
			m := start(t, `import quickpy
items = [1]
job = quickpy.tools.action(items=items)
alias = job
print("created")
items.append(2)
return `+expr)
			for range 50 {
				ev, err := m.Step()
				if err != nil || ev.Call != nil || ev.Done || m.Pending() != nil {
					t.Fatalf("before await: %#v, %v", ev, err)
				}
				if ev.Text == "created\n" {
					break
				}
			}
			m = checkpoint(t, m)
			if m.Pending() != nil || m.Resolve(nil) == nil {
				t.Fatal("unstarted call accepted a result")
			}
			want := &Call{"action", map[string]any{"items": []any{int64(1), int64(2)}}}
			if got := runUntilBoundary(t, m).Call; !reflect.DeepEqual(got, want) {
				t.Fatalf("expected dispatch with updated arguments, got %#v", got)
			}
			m = checkpoint(t, m)
			if !reflect.DeepEqual(m.Pending(), want) {
				t.Fatalf("pending call lost: %#v", m.Pending())
			}
			if err := m.Resolve(int64(11)); err != nil {
				t.Fatal(err)
			}
			m = checkpoint(t, m)
			if ev := runUntilBoundary(t, m); !ev.Done || ev.Value != int64(11) || ev.Call != nil {
				t.Fatalf("expected resolved value once: %#v", ev)
			}
		})
	}
}

func TestInvalidAwait(t *testing.T) {
	for _, tc := range []struct {
		expr string
		want string
	}{
		{"await 42", "awaitable"},
		{"quickpy.run(None)", "awaitable"},
		{"await result", "awaitable"},
		{"await alias", "reuse"},
		{"quickpy.run(job)", "reuse"},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			m := start(t, `import quickpy
job = quickpy.call("read")
alias = job
result = await job
return `+tc.expr)
			if c := runUntilBoundary(t, m).Call; c == nil || c.Name != "read" {
				t.Fatalf("missing start: %#v", c)
			}
			if err := m.Resolve(int64(3)); err != nil {
				t.Fatal(err)
			}
			m = checkpoint(t, m)
			for range 20 {
				ev, err := m.Step()
				if err != nil {
					if !strings.Contains(err.Error(), "line 5") || !strings.Contains(err.Error(), tc.want) {
						t.Fatalf("unexpected error: %v", err)
					}
					return
				}
				if ev.Call != nil || ev.Done {
					t.Fatalf("invalid await succeeded or started twice: %#v", ev)
				}
			}
			t.Fatal("no error")
		})
	}
}
