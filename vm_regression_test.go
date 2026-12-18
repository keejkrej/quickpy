package quickpy

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"
)

func TestVMClippedTextOwnsPrefix(t *testing.T) {
	s := "OK🍋" + strings.Repeat("x", 1<<20)
	got := clipUTF8(s, 4)
	if got != "OK" || unsafe.StringData(got) == unsafe.StringData(s) {
		t.Fatal("clipped text must retain only its complete UTF-8 prefix")
	}
}

func TestVMCancelledResumeSkipsRestore(t *testing.T) {
	r := vmRuntime(t, RuntimeOptions{})
	part := vmWait(t, vmStart(t, r, ExecuteRequest{
		Source: "return 42", InstructionSlice: 1, Timeout: time.Minute,
	}), "")
	var c vmCheckpoint
	if err := json.Unmarshal(part.Continuation[:len(part.Continuation)-sha256.Size], &c); err != nil {
		t.Fatal(err)
	}
	// Authenticated test fixtures with broken program/image data make any
	// unnecessary attempt to compile or restore observable as an immediate error.
	for _, want := range []Kind{KindCancelled, KindTimedOut} {
		test := c
		ctx := t.Context()
		if want == KindCancelled {
			cancelled, cancel := context.WithCancel(ctx)
			cancel()
			ctx = cancelled
			test.Source = "return ("
		} else {
			test.Started = test.Started.Add(-time.Hour)
			test.Machine = []byte("invalid image")
		}
		body, err := json.Marshal(test)
		if err != nil {
			t.Fatal(err)
		}
		data := append(body, continuationMAC(r.opts.ContinuationKey, body)...)
		e, err := r.Resume(ctx, data, 0)
		if err != nil {
			t.Fatal(err)
		}
		if res := vmWait(t, e, want); res.Instructions != part.Instructions || res.ExecutionID != part.ExecutionID {
			t.Fatalf("cancelled run advanced or changed ID: %+v", res)
		}
		data[len(data)-1] ^= 1
		if e, err := r.Resume(ctx, data, 0); e != nil || err == nil {
			t.Fatal("cancellation bypassed authentication")
		}
	}
}

func TestWASMInitialStateTypedNilContainers(t *testing.T) {
	eng := &fakeEngine{executeFn: func(_ context.Context, req engineRequest) (engineResult, error) {
		return engineResult{State: req.InitialState, StateWritten: true}, nil
	}}
	r := testRuntime(t, RuntimeOptions{MaxMemoryBytes: 8 << 20, MaxExecutions: 1}, eng)
	defer r.Close(context.Background())
	for _, tc := range []struct{ input, want Value }{
		{[]any(nil), []any{}},
		{map[string]any(nil), map[string]any{}},
		{
			map[string]any{"items": []any{nil, []any(nil), map[string]any{"child": map[string]any(nil)}}},
			map[string]any{"items": []any{nil, []any{}, map[string]any{"child": map[string]any{}}}},
		},
	} {
		e, err := r.Execute(t.Context(), ExecuteRequest{Filename: "main.py", Source: "pass", InitialState: tc.input})
		if err != nil {
			t.Fatal(err)
		}
		res, err := e.Wait(t.Context())
		if err != nil || !res.HasState() || !reflect.DeepEqual(res.State, tc.want) {
			t.Errorf("input %#v: state %#v, err %v; want %#v", tc.input, res.State, err, tc.want)
		}
	}
}

func TestVMTypedNilBoundaries(t *testing.T) {
	r := vmRuntime(t, RuntimeOptions{})
	input := []any{[]any(nil), map[string]any(nil), []any{}, map[string]any{}}
	want := []any{nil, nil, []any{}, map[string]any{}}
	waits := 0
	if err := r.RegisterDurableTool("job", DurableTool{
		Start: func(context.Context, ToolCall) (Value, error) { return input, nil },
		Wait: func(_ context.Context, call ToolCall, token Value) (Value, error) {
			waits++
			if !reflect.DeepEqual(token, want) || !reflect.DeepEqual(call.Args, map[string]any{"x": want}) {
				t.Errorf("wait %d: token=%#v args=%#v", waits, token, call.Args)
			}
			if waits == 1 {
				return nil, ErrPending
			}
			return input, nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	part := vmWait(t, vmStart(t, r, ExecuteRequest{InitialState: input, Source: `
import quickpy
out = await quickpy.tools.job(x=quickpy.get_state())
quickpy.set_state(out)
return out
`}), "")
	res := vmWait(t, vmResume(t, r, part, 0), "")
	if waits != 2 || !res.HasState() || !reflect.DeepEqual(res.State, want) || !reflect.DeepEqual(res.Value, want) {
		t.Fatalf("waits=%d, result=%+v", waits, res)
	}
}

func TestVMStateLimitBeforeFinish(t *testing.T) {
	// Exercise the engine directly: state accounting must finish while the
	// execution deadline is active, before Execution.finish sees the result.
	v := &vmRun{vmCheckpoint: vmCheckpoint{
		Source:     "import quickpy\nquickpy.set_state('<' * 1000000)",
		Limits:     resolvedRequest{MaxInstructions: 100, MaxMemoryBytes: 8 << 20},
		MaxMessage: 1024, MaxState: 16,
	}}
	_, err := (vmEngine{}).Execute(t.Context(), engineRequest{VM: v})
	var qe *Error
	if !errors.As(err, &qe) || qe.Kind != KindLimitExceeded {
		t.Fatalf("oversized state returned from engine: %v", err)
	}

	// JSON escaping can exceed the limit even when raw text fits.
	r := vmRuntime(t, RuntimeOptions{MaxStateBytes: 8})
	vmWait(t, vmStart(t, r, ExecuteRequest{Source: "import quickpy\nquickpy.set_state('<<')"}), KindLimitExceeded)
	res := vmWait(t, vmStart(t, r, ExecuteRequest{Source: "import quickpy\nquickpy.set_state('<')"}), "")
	if !res.HasState() || res.State != "<" {
		t.Fatalf("state exactly at limit: %+v", res)
	}
}

func TestVMValueEncodedBudget(t *testing.T) {
	for _, v := range []Value{
		nil, false, true, int64(-105), 1.23e-8, 1.1e24, "🍋",
		"\"\\\b\f\n\r\t&<>\x00\x1f\u2028\u2029",
		[]any{}, map[string]any{}, map[string]any{"<": []any{"&", int64(42), nil}, "d": false},
	} {
		encoded, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		b := valueBudget{nodes: 100, bytes: len(encoded)}
		if err := b.check(v, 0); err != nil || b.bytes != 0 {
			t.Errorf("%s: %v, %d bytes left", encoded, err, b.bytes)
		}
		b.bytes = len(encoded) - 1
		if err := b.check(v, 0); !errors.Is(err, errValueSize) {
			t.Errorf("%s: short budget: %v", encoded, err)
		}
	}
}

func TestVMRejectInvalidSourceEncoding(t *testing.T) {
	r := vmRuntime(t, RuntimeOptions{})
	e, err := r.Execute(t.Context(), ExecuteRequest{Filename: "main.py", Source: "# \xff\nreturn 1", InstructionSlice: 1})
	var qe *Error
	if e != nil || !errors.As(err, &qe) || qe.Kind != KindInvalidRequest {
		t.Fatalf("invalid UTF-8 admitted: %v, %v", e, err)
	}
}

func TestVMRejectDeepSourceBeforeToolDispatch(t *testing.T) {
	r := vmRuntime(t, RuntimeOptions{})
	var calls atomic.Int32
	if err := r.RegisterTool("answer", func(context.Context, ToolCall) (Value, error) {
		calls.Add(1)
		return int64(42), nil
	}); err != nil {
		t.Fatal(err)
	}
	const prefix = "import quickpy\r\ncafé = await quickpy.tools.answer()\r\nreturn "
	for _, tc := range []struct{ name, expr string }{
		{"lexical", strings.Repeat("(", 201) + "1" + strings.Repeat(")", 201)},
		{"lowering", "1" + strings.Repeat(" + 1", 400)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, err := r.Execute(t.Context(), ExecuteRequest{Filename: "depth.py", Source: prefix + tc.expr})
			if err != nil {
				t.Fatal(err)
			}
			res, err := e.Wait(t.Context())
			var qe *Error
			if !errors.As(err, &qe) || qe.Kind != KindScriptError || qe.Script == nil {
				t.Errorf("want script error, got %v", err)
			} else if qe.Script.Filename != "depth.py" || qe.Script.Line != 3 {
				t.Errorf("want depth.py:3, got %+v", qe.Script)
			}
			if res.Status != StatusFailed || res.Instructions != 0 || res.ToolCalls != 0 || calls.Load() != 0 ||
				len(res.Outputs) != 0 || res.HasState() || res.State != nil || res.Continuation != nil || res.Value != nil {
				t.Errorf("rejected script: %+v, calls=%d", res, calls.Load())
			}
		})
	}
	res := vmWait(t, vmStart(t, r, ExecuteRequest{Source: prefix + "café\r\n"}), "")
	if res.Status != StatusCompleted || res.Value != int64(42) || res.ToolCalls != 1 || calls.Load() != 1 {
		t.Fatalf("valid script after rejection: %+v, calls=%d", res, calls.Load())
	}
}

func TestVMResumeReservesBeforeAuthentication(t *testing.T) {
	r := vmRuntime(t, RuntimeOptions{})
	part := vmWait(t, vmStart(t, r, ExecuteRequest{Source: "return 42", InstructionSlice: 1}), "")
	bad := make([]byte, len(part.Continuation))
	check := func(want Kind) {
		t.Helper()
		e, err := r.Resume(t.Context(), bad, 0)
		var qe *Error
		if e != nil || !errors.As(err, &qe) || qe.Kind != want {
			t.Fatalf("Resume: %v, %v, want %s", e, err, want)
		}
	}
	check(KindInvalidRequest)
	waitActive(t, r, 0)
	release := make(chan struct{})
	defer close(release)
	e := vmStart(t, r, ExecuteRequest{Source: "print(1)", EventSink: func(Event) { <-release }})
	check(KindCapacityExceeded)
	e.Cancel()
}

func TestVMCloseDuringResume(t *testing.T) {
	r := vmRuntime(t, RuntimeOptions{})
	var waits, cancels atomic.Int32
	if err := r.RegisterDurableTool("job", DurableTool{
		Start: func(context.Context, ToolCall) (Value, error) { return "ticket", nil },
		Wait: func(context.Context, ToolCall, Value) (Value, error) {
			waits.Add(1)
			return nil, ErrPending
		},
		Cancel: func(context.Context, ToolCall, Value) error { cancels.Add(1); return nil },
	}); err != nil {
		t.Fatal(err)
	}
	part := vmWait(t, vmStart(t, r, ExecuteRequest{Source: "import quickpy\nawait quickpy.tools.job()"}), "")
	type outcome struct {
		e   *Execution
		err error
	}
	done := make(chan outcome, 1)
	func() {
		// Stop the restore at the tool snapshot while Close cancels its slot.
		r.toolMu.Lock()
		defer r.toolMu.Unlock()
		go func() {
			e, err := r.Resume(t.Context(), part.Continuation, 0)
			done <- outcome{e, err}
		}()
		waitActive(t, r, 1)
		short, cancel := context.WithCancel(t.Context())
		cancel()
		if err := r.Close(short); !errors.Is(err, context.Canceled) {
			t.Fatalf("Close did not wait for restore: %v", err)
		}
	}()
	select {
	case got := <-done:
		if got.err != nil {
			t.Fatal(got.err)
		}
		vmWait(t, got.e, KindCancelled)
	case <-time.After(2 * time.Second):
		t.Fatal("Resume blocked after Close")
	}
	if err := r.Close(t.Context()); err != nil || waits.Load() != 1 || cancels.Load() != 1 {
		t.Fatalf("Close: %v, waits=%d cancels=%d", err, waits.Load(), cancels.Load())
	}
}

func TestVMSlicedAsyncLoop(t *testing.T) {
	const source = `
import quickpy
async def update(d, i):
    d["n"] += await quickpy.tools.echo(x=i)
    d["history"] += [d["n"]]
    print(d["n"])
async def run():
    d = {"n": 0, "history": []}
    alias = d["history"]
    quickpy.tools.echo(x=99)
    for i in range(1, 4):
        await update(d, i)
    quickpy.set_state(d)
    return alias
return await run()
`
	type outcome struct {
		value, state Value
		outputs      []Event
		instructions uint64
		count        int
		args         []Value
	}
	run := func(slice uint64) outcome {
		var got outcome
		r, err := New(RuntimeOptions{MaxMemoryBytes: 8 << 20, MaxExecutions: 1})
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close(context.Background())
		if err := r.RegisterTool("echo", func(_ context.Context, call ToolCall) (Value, error) {
			x := call.Args.(map[string]any)["x"]
			got.args = append(got.args, x)
			return x, nil
		}); err != nil {
			t.Fatal(err)
		}
		e, err := r.Execute(t.Context(), ExecuteRequest{Filename: "main.py", Source: source, InstructionSlice: slice})
		if err != nil {
			t.Fatal(err)
		}
		for {
			res, err := e.Wait(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if slice == 1 && res.Instructions != got.instructions+1 {
				t.Fatalf("instruction count %d -> %d", got.instructions, res.Instructions)
			}
			got.instructions = res.Instructions
			got.outputs = append(got.outputs, res.Outputs...)
			if res.Status == StatusCompleted && res.HasState() {
				got.value, got.state, got.count = res.Value, res.State, res.ToolCalls
				return got
			}
			if slice == 0 || res.Status != StatusSuspended || res.HasState() {
				t.Fatalf("unexpected slice result: %+v", res)
			}
			e, err = r.Resume(t.Context(), res.Continuation, slice)
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	full := run(0)
	history := []any{int64(1), int64(3), int64(6)}
	if !reflect.DeepEqual(full.value, history) ||
		!reflect.DeepEqual(full.state, map[string]any{"n": int64(6), "history": history}) ||
		!reflect.DeepEqual(full.outputs, []Event{TextEvent{"1\n"}, TextEvent{"3\n"}, TextEvent{"6\n"}}) ||
		!reflect.DeepEqual(full.args, []Value{int64(1), int64(2), int64(3)}) || full.count != 3 {
		t.Fatalf("unexpected uninterrupted run: %+v", full)
	}
	if sliced := run(1); !reflect.DeepEqual(sliced, full) {
		t.Fatalf("sliced: %+v, uninterrupted: %+v", sliced, full)
	}
}
