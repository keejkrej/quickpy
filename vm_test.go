package quickpy

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"
)

func vmRuntime(t *testing.T, opts RuntimeOptions) *Runtime {
	t.Helper()
	opts.MaxExecutions = 1
	if opts.MaxMemoryBytes == 0 {
		opts.MaxMemoryBytes = 8 << 20
	}
	r, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := r.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	return r
}

func TestVMDefault(t *testing.T) {
	r := vmRuntime(t, RuntimeOptions{})
	e, err := r.Execute(t.Context(), ExecuteRequest{Filename: "main.py", Source: `print(6 * 7)`})
	if err != nil {
		t.Fatal(err)
	}
	res, err := e.Wait(t.Context())
	if err != nil || res.Status != StatusCompleted || len(res.Outputs) != 1 || res.Outputs[0] != (TextEvent{Text: "42\n"}) {
		t.Fatalf("Wait: %+v, %v", res, err)
	}
}

func vmStart(t *testing.T, r *Runtime, req ExecuteRequest) *Execution {
	t.Helper()
	req.Filename = "main.py"
	e, err := r.Execute(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func vmResume(t *testing.T, r *Runtime, prev Result, slice uint64) *Execution {
	t.Helper()
	if prev.Status != StatusSuspended || len(prev.Continuation) == 0 || prev.StateWritten || prev.Value != nil {
		t.Fatalf("expected suspended: %+v", prev)
	}
	e, err := r.Resume(t.Context(), prev.Continuation, slice)
	if err != nil || e.ID() != prev.ExecutionID {
		t.Fatalf("Resume: %v, %v", e, err)
	}
	return e
}

func vmWait(t *testing.T, e *Execution, want Kind) Result {
	t.Helper()
	waitDone(t, e)
	res, err := e.Wait(t.Context())
	if want != "" {
		var qe *Error
		if !errors.As(err, &qe) || qe.Kind != want || qe.ExecutionID != e.ID() || res.Status != statusForError(&Error{Kind: want}) ||
			res.HasState() || res.Continuation != nil || res.Value != nil {
			t.Fatalf("Wait: %+v, %v, want %s", res, err, want)
		}
	} else if err != nil {
		t.Fatalf("Wait: %+v, %v", res, err)
	}
	return res
}

func TestVMFreshRuntimeMidLoop(t *testing.T) {
	var events []Event
	opts := RuntimeOptions{EventSink: func(ev Event) { events = append(events, ev) }}
	initial := map[string]any{"n": int64(2)}
	r := vmRuntime(t, opts)
	e := vmStart(t, r, ExecuteRequest{InitialState: initial, InstructionSlice: 30, Source: `
import quickpy
state = quickpy.get_state()
quickpy.set_state("uncommitted")
for i in range(10):
    state["n"] = state["n"] + i
    print(i)
quickpy.set_state(state)
return [state]
`})
	initial["n"] = int64(900)
	part := vmWait(t, e, "")
	if part.Instructions != 30 || len(part.Outputs) == 0 || len(part.Outputs) >= 10 {
		t.Fatalf("expected yield in loop, got %d instructions, %v", part.Instructions, part.Outputs)
	}
	if err := r.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	clear(part.Continuation)
	part = vmWait(t, e, "")
	final := vmResume(t, vmRuntime(t, opts), part, 0)
	clear(part.Continuation)
	got := vmWait(t, final, "")
	want := map[string]any{"n": int64(47)}
	if got.Status != StatusCompleted || got.Instructions <= part.Instructions || !got.HasState() ||
		!reflect.DeepEqual(got.Value, []any{want}) || !reflect.DeepEqual(got.State, want) ||
		!reflect.DeepEqual(append(part.Outputs, got.Outputs...), events) || len(events) != 10 {
		t.Fatalf("resumed: %+v, events %v", got, events)
	}
	for i, ev := range events {
		if ev != (TextEvent{Text: fmt.Sprintln(i)}) {
			t.Fatalf("event %d: %+v", i, ev)
		}
	}
	got.Value.([]any)[0].(map[string]any)["n"] = nil
	got.State.(map[string]any)["n"] = nil
	again := vmWait(t, final, "")
	if !reflect.DeepEqual(again.Value, []any{want}) || !reflect.DeepEqual(again.State, want) {
		t.Fatalf("Wait aliases retained values: %+v", again)
	}
}

func TestVMDurableResume(t *testing.T) {
	var starts, waits, cancels int
	var ordinary []string
	var key, run string
	var events []Event
	token := map[string]any{"id": int64(math.MaxInt64), "extra": []any{float64(1), nil, true}}
	d := DurableTool{
		Start: func(_ context.Context, call ToolCall) (Value, error) {
			starts++
			key, run = call.Key, call.ExecutionID
			call.Args.(map[string]any)["x"] = nil
			return token, nil
		},
		Wait: func(_ context.Context, call ToolCall, handle Value) (Value, error) {
			waits++
			if key == "" || call.Key != key || call.ExecutionID != run || call.Args.(map[string]any)["x"] != int64(3) || !reflect.DeepEqual(handle, token) {
				t.Errorf("call: %+v, token: %#v", call, handle)
			}
			handle.(map[string]any)["id"] = nil
			call.Args.(map[string]any)["x"] = nil
			if waits < 3 {
				return nil, fmt.Errorf("still waiting: %w", ErrPending)
			}
			return int64(4), nil
		},
		Cancel: func(context.Context, ToolCall, Value) error { cancels++; return nil },
	}
	makeRuntime := func() *Runtime {
		r := vmRuntime(t, RuntimeOptions{
			MaxToolCalls: 3, EventSink: func(e Event) { events = append(events, e) },
		})
		if err := r.RegisterDurableTool("work", d); err != nil {
			t.Fatal(err)
		}
		if err := r.RegisterTool("echo", func(_ context.Context, c ToolCall) (Value, error) {
			ordinary = append(ordinary, c.Key)
			return c.Args.(map[string]any)["x"], nil
		}); err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := makeRuntime()
	part := vmWait(t, vmStart(t, r, ExecuteRequest{Source: `
import quickpy
async def run():
    a = await quickpy.tools.echo(x=3)
    b = await quickpy.tools.work(x=a)
    c = await quickpy.tools.echo(x=3)
    return a + b + c
return await run()
`}), "")
	if starts != 1 || waits != 1 || part.ToolCalls != 2 || run != part.ExecutionID || len(ordinary) != 1 {
		t.Fatalf("start: %+v, starts=%d waits=%d ordinary=%v", part, starts, waits, ordinary)
	}
	if err := r.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	next := vmWait(t, vmResume(t, makeRuntime(), part, 0), "")
	if next.Instructions != part.Instructions || next.ToolCalls != 2 || waits != 2 {
		t.Fatalf("wait advanced VM: %+v", next)
	}
	got := vmWait(t, vmResume(t, makeRuntime(), next, 0), "")
	if got.Status != StatusCompleted || got.Value != int64(10) || got.ToolCalls != 3 || starts != 1 || waits != 3 || cancels != 0 ||
		len(ordinary) != 2 || ordinary[0] == ordinary[1] || ordinary[0] == key || ordinary[1] == key {
		t.Fatalf("result: %+v, starts=%d waits=%d cancels=%d ordinary=%v", got, starts, waits, cancels, ordinary)
	}
	var want []Event
	for i, name := range []string{"echo", "work", "echo"} {
		for _, phase := range []string{"started", "finished"} {
			want = append(want, ToolEvent{Phase: phase, CallID: fmt.Sprint(i + 1), Name: name})
		}
	}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("tool events: %v", events)
	}
}

func TestVMRejectBadContinuation(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	opts := RuntimeOptions{ContinuationKey: key}
	r := vmRuntime(t, opts)
	tool := func(context.Context, ToolCall) (Value, error) { t.Error("unexpected dispatch"); return nil, nil }
	if err := r.RegisterTool("foo", tool); err != nil {
		t.Fatal(err)
	}
	part := vmWait(t, vmStart(t, r, ExecuteRequest{
		InstructionSlice: 1, Source: "import quickpy\nreturn await quickpy.tools.foo()",
	}), "")
	data := part.Continuation
	if len(data) <= sha256.Size {
		t.Fatalf("no checkpoint: %+v", part)
	}
	reject := func(r *Runtime, data []byte) {
		t.Helper()
		e, err := r.Resume(t.Context(), data, 0)
		var qe *Error
		if e != nil || !errors.As(err, &qe) || qe.Kind != KindInvalidRequest {
			t.Fatalf("Resume = %v, %v", e, err)
		}
	}
	reject(r, nil)
	reject(r, data[:len(data)-1])
	reject(r, make([]byte, maxContinuationBytes+1))
	corrupt := bytes.Clone(data)
	corrupt[len(corrupt)/2] ^= 1
	reject(r, corrupt)
	// Even a correctly authenticated continuation must obey semantic checks.
	for _, change := range []func(*vmCheckpoint){
		func(c *vmCheckpoint) { c.Version = "future" },
		func(c *vmCheckpoint) { c.Source = "return 7" },
		func(c *vmCheckpoint) { c.Machine = []byte("garbage") },
		func(c *vmCheckpoint) { c.Calls = -1 },
		func(c *vmCheckpoint) { c.OutputBytes = -1 },
		func(c *vmCheckpoint) { c.Instructions = c.Limits.MaxInstructions },
		func(c *vmCheckpoint) { c.Pending = &pendingOperation{Name: "foo"} },
	} {
		var c vmCheckpoint
		if err := json.Unmarshal(data[:len(data)-sha256.Size], &c); err != nil {
			t.Fatal(err)
		}
		change(&c)
		body, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		reject(r, append(body, continuationMAC(key, body)...))
	}
	other := vmRuntime(t, opts)
	reject(other, data) // missing
	if err := other.RegisterDurableTool("foo", DurableTool{
		Start: tool, Wait: func(context.Context, ToolCall, Value) (Value, error) { return nil, nil },
	}); err != nil {
		t.Fatal(err)
	}
	reject(other, data) // wrong kind
	if err := r.RegisterTool("extra", tool); err != nil {
		t.Fatal(err)
	}
	reject(r, data) // extra
	for _, opts := range []RuntimeOptions{
		{ContinuationKey: bytes.Repeat([]byte{8}, 32)},
		{ContinuationKey: key, MaxToolCalls: 1},
		{ContinuationKey: key, MaxInstructions: 10},
		{ContinuationKey: key, DefaultTimeout: time.Second},
		{ContinuationKey: key, MaxOutputBytes: 2},
		{ContinuationKey: key, MaxMemoryBytes: 1 << 20},
	} {
		r := vmRuntime(t, opts)
		if err := r.RegisterTool("foo", tool); err != nil {
			t.Fatal(err)
		}
		reject(r, data)
	}
}

func TestVMCumulativeLimits(t *testing.T) {
	r := vmRuntime(t, RuntimeOptions{MaxInstructions: 100})
	if _, err := r.Execute(t.Context(), ExecuteRequest{Filename: "x", MaxInstructions: 101}); err == nil {
		t.Fatal("loosened instruction ceiling")
	}
	loop := ExecuteRequest{Source: "while True:\n    pass", MaxInstructions: 17, InstructionSlice: 9}
	part := vmWait(t, vmStart(t, r, loop), "")
	limited := vmWait(t, vmResume(t, r, part, 8), KindLimitExceeded)
	if limited.Instructions != 17 {
		t.Fatalf("instruction count: %d", limited.Instructions)
	}
	one := vmRuntime(t, RuntimeOptions{MaxResumes: 1})
	part = vmWait(t, vmStart(t, one, loop), "")
	vmWait(t, vmResume(t, one, part, 1), KindLimitExceeded)
	var calls int
	if err := r.RegisterTool("work", func(context.Context, ToolCall) (Value, error) {
		calls++
		return nil, nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, req := range []ExecuteRequest{
		{Source: "print('a')\nprint('b')", MaxOutputBytes: 3},
		{Source: "import quickpy\nawait quickpy.tools.work()\nawait quickpy.tools.work()", MaxToolCalls: 1},
	} {
		req.InstructionSlice = 1
		e := vmStart(t, r, req)
		var text string
		for {
			res, err := e.Wait(t.Context())
			for _, ev := range res.Outputs {
				text += ev.(TextEvent).Text
			}
			if err != nil {
				vmWait(t, e, KindLimitExceeded)
				break
			}
			e = vmResume(t, r, res, 1)
		}
		if req.MaxOutputBytes != 0 && text != "a\nb" {
			t.Fatalf("cumulative output: %q", text)
		}
	}
	if calls != 1 {
		t.Fatalf("calls=%d", calls)
	}
}

func TestVMDurableAbort(t *testing.T) {
	for _, mode := range []string{"cancel", "timeout", "error", "panic", "resume cap"} {
		t.Run(mode, func(t *testing.T) {
			r := vmRuntime(t, RuntimeOptions{MaxResumes: 1})
			var key string
			var waits, cancels int
			entered := make(chan struct{})
			d := DurableTool{
				Start: func(_ context.Context, call ToolCall) (Value, error) {
					key = call.Key
					return "ticket", nil
				},
				Wait: func(ctx context.Context, _ ToolCall, _ Value) (Value, error) {
					waits++
					if waits == 1 || mode == "resume cap" {
						return nil, ErrPending
					}
					switch mode {
					case "cancel":
						close(entered)
						<-ctx.Done()
						return nil, ctx.Err()
					case "panic":
						panic("broken host operation")
					default:
						return nil, &ToolError{Code: "denied", Message: "no access"}
					}
				},
				Cancel: func(ctx context.Context, call ToolCall, token Value) error {
					if ctx.Err() != nil || call.Key != key || token != "ticket" {
						t.Errorf("Cancel: ctx=%v call=%+v token=%v", ctx.Err(), call, token)
					}
					cancels++
					return nil
				},
			}
			if err := r.RegisterDurableTool("work", d); err != nil {
				t.Fatal(err)
			}
			if err := r.RegisterTool("work", d.Start); err == nil {
				t.Fatal("duplicate tool registration")
			}
			part := vmWait(t, vmStart(t, r, ExecuteRequest{
				Timeout: time.Minute, Source: "import quickpy\nquickpy.set_state(42)\nreturn await quickpy.tools.work()",
			}), "")
			if mode == "timeout" {
				// Move the authenticated start time back to model time spent
				// suspended, without racing a short wall-clock timeout.
				var c vmCheckpoint
				if err := json.Unmarshal(part.Continuation[:len(part.Continuation)-sha256.Size], &c); err != nil {
					t.Fatal(err)
				}
				c.Started = c.Started.Add(-time.Hour)
				body, err := json.Marshal(c)
				if err != nil {
					t.Fatal(err)
				}
				part.Continuation = append(body, continuationMAC(r.opts.ContinuationKey, body)...)
			}
			e := vmResume(t, r, part, 0)
			if mode == "cancel" {
				select {
				case <-entered:
				case <-time.After(2 * time.Second):
					t.Fatal("Wait was never called")
				}
				if _, err := r.Resume(t.Context(), part.Continuation, 0); err == nil {
					t.Fatal("Resume bypassed capacity")
				}
				e.Cancel()
			}
			want := map[string]Kind{"cancel": KindCancelled, "timeout": KindTimedOut, "error": KindScriptError, "panic": KindHostFault, "resume cap": KindLimitExceeded}
			vmWait(t, e, want[mode])
			if cancels != 1 || mode == "timeout" && waits != 1 {
				t.Fatalf("cancels=%d waits=%d", cancels, waits)
			}
		})
	}
}

func TestVMLateStartCleanup(t *testing.T) {
	r := vmRuntime(t, RuntimeOptions{})
	entered := make(chan string, 1)
	release := make(chan struct{})
	cancelled := make(chan string, 1)
	if err := r.RegisterDurableTool("slow", DurableTool{
		Start: func(_ context.Context, call ToolCall) (Value, error) {
			entered <- call.Key
			<-release // Deliberately ignore cancellation while submitting.
			return "late", nil
		},
		Wait: func(context.Context, ToolCall, Value) (Value, error) {
			t.Error("Wait called after cancellation")
			return nil, nil
		},
		Cancel: func(ctx context.Context, call ToolCall, token Value) error {
			if token != "late" || ctx.Err() != nil {
				t.Errorf("Cancel: ctx=%v token=%v", ctx.Err(), token)
			}
			cancelled <- call.Key
			return nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	e := vmStart(t, r, ExecuteRequest{Source: "import quickpy\nawait quickpy.tools.slow()"})
	var key string
	select {
	case key = <-entered:
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("Start never called")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	err := r.Close(ctx)
	close(release)
	if err != nil {
		t.Fatalf("Close waited for noncooperative Start: %v", err)
	}
	vmWait(t, e, KindCancelled)
	select {
	case got := <-cancelled:
		if got != key || key == "" {
			t.Fatalf("Cancel key %q, Start key %q", got, key)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("missing cancellation of late token")
	}
}

func TestVMKeyOwnershipAndDefaultLimit(t *testing.T) {
	key := bytes.Repeat([]byte{9}, 32)
	first := vmRuntime(t, RuntimeOptions{ContinuationKey: key})
	second := vmRuntime(t, RuntimeOptions{ContinuationKey: bytes.Clone(key)})
	clear(key)
	if _, err := first.Execute(t.Context(), ExecuteRequest{Filename: "main.py", MaxInstructions: 1_000_001}); err == nil {
		t.Fatal("default instruction limit missing")
	}
	part := vmWait(t, vmStart(t, first, ExecuteRequest{Source: "return 42", InstructionSlice: 1}), "")
	res := vmWait(t, vmResume(t, second, part, 0), "")
	if res.Value != int64(42) {
		t.Fatalf("resume: %+v", res)
	}
}

func TestVMIsolationAndErrors(t *testing.T) {
	r := vmRuntime(t, RuntimeOptions{MaxToolResultBytes: 16, MaxStateBytes: 16})
	for _, source := range []string{"import os", "import socket", "open('main.py')", "import quickpy\nawait quickpy.tools.missing()"} {
		vmWait(t, vmStart(t, r, ExecuteRequest{Source: source}), KindScriptError)
	}
	if err := r.RegisterTool("bad", func(context.Context, ToolCall) (Value, error) { return int(1), nil }); err != nil {
		t.Fatal(err)
	}
	if err := r.RegisterTool("big", func(context.Context, ToolCall) (Value, error) { return strings.Repeat("x", 17), nil }); err != nil {
		t.Fatal(err)
	}
	vmWait(t, vmStart(t, r, ExecuteRequest{Source: "import quickpy\nawait quickpy.tools.bad()"}), KindProtocolError)
	vmWait(t, vmStart(t, r, ExecuteRequest{Source: "import quickpy\nawait quickpy.tools.big()"}), KindLimitExceeded)
	vmWait(t, vmStart(t, r, ExecuteRequest{Source: "import quickpy\nquickpy.set_state('abcdefghijklmnopqrst')"}), KindLimitExceeded)
	vmWait(t, vmStart(t, r, ExecuteRequest{Source: `return "x" * 999999999`}), KindLimitExceeded)
	vmWait(t, vmStart(t, r, ExecuteRequest{Source: "print(1)", EventSink: func(Event) { panic("broken sink") }}), KindHostFault)
	vmWait(t, vmStart(t, r, ExecuteRequest{Source: "while True:\n    pass", Timeout: time.Nanosecond}), KindTimedOut)
	e := vmStart(t, r, ExecuteRequest{Source: "while True:\n    pass"})
	e.Cancel()
	vmWait(t, e, KindCancelled)
	res := vmWait(t, vmStart(t, r, ExecuteRequest{Source: "return 42"}), "")
	if res.Value != int64(42) || res.Instructions == 0 {
		t.Fatalf("unhealthy after errors: %+v", res)
	}
}

func TestVMOptionsRejectedOnWASM(t *testing.T) {
	opts := RuntimeOptions{
		Artifact:       ArtifactSource{Bytes: syntheticArtifact(t, "completed.wasm")},
		MaxMemoryBytes: 16 << 20, MaxExecutions: 1,
	}
	r, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close(context.Background())
	for _, req := range []ExecuteRequest{{MaxInstructions: 1}, {InstructionSlice: 1}} {
		req.Filename = "x.py"
		if _, err := r.Execute(t.Context(), req); err == nil {
			t.Fatal("accepted VM instruction option")
		}
	}
	if _, err := r.Resume(t.Context(), nil, 1); err == nil {
		t.Fatal("accepted Resume")
	}
	if err := r.RegisterDurableTool("work", DurableTool{
		Start: func(context.Context, ToolCall) (Value, error) { return nil, nil },
		Wait:  func(context.Context, ToolCall, Value) (Value, error) { return nil, nil },
	}); err == nil {
		t.Fatal("accepted durable tool")
	}
	opts.MaxInstructions = 1
	if _, err := New(opts); err == nil {
		t.Fatal("accepted VM limit with artifact")
	}
}
