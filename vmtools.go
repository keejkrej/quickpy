package quickpy

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/keejkrej/quickpy/internal/pyvm"
)

func (v *vmRun) checkResult(value Value) error {
	return vmValue(value, min(v.MaxResult, v.MaxMessage), "tool result")
}

func (v *vmRun) checkArgs(call *pyvm.Call) error {
	return vmValue(call.Args, v.MaxMessage-len(call.Name), "tool arguments")
}

func (v *vmRun) call(ctx context.Context, call *pyvm.Call) ToolCall {
	deadline, _ := ctx.Deadline()
	return ToolCall{
		Name: call.Name, Args: cloneValue(call.Args), ExecutionID: v.ID,
		Key: v.ID + ":" + strconv.Itoa(v.Calls), Deadline: deadline,
	}
}

func (v *vmRun) toolError(name string, err error) *Error {
	code, msg := "tool_error", "tool call failed"
	var te *ToolError
	if errors.As(err, &te) && te != nil {
		code, msg = clipUTF8(te.Code, 128), clipUTF8(te.Message, 4096)
	}
	typ := "ToolError"
	if code == "tool_not_found" {
		typ = "ToolNotFoundError"
	}
	return &Error{
		Kind: KindScriptError, Status: StatusFailed, Op: "tool", Cause: err, Message: msg,
		Script: &ScriptErrorInfo{Filename: v.Filename, Type: typ, Message: msg},
		Tool:   &ToolCause{Tool: name, Code: code, Message: msg, CallID: strconv.Itoa(v.Calls)},
	}
}

// Do not hold an execution slot for a host callback that ignores cancellation.
// The unbuffered handoff gives exactly one owner responsibility for cleaning
// up a successful Start, even when its token arrives after cancellation.
func invokeTool(ctx context.Context, fn func() (Value, error), abandoned func(Value)) (Value, error) {
	type outcome struct {
		value      Value
		err        error
		panicValue any
	}
	done := make(chan outcome)
	go func() {
		var out outcome
		defer func() {
			out.panicValue = recover()
			select {
			case done <- out:
			case <-ctx.Done():
				if abandoned != nil && out.err == nil && out.panicValue == nil {
					abandoned(out.value)
				}
			}
		}()
		if ctx.Err() == nil {
			out.value, out.err = fn()
		} else {
			out.err = ctx.Err()
		}
	}()
	select {
	case out := <-done:
		if out.panicValue != nil {
			panic(out.panicValue)
		}
		return out.value, out.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// A new call consumes one slot. Only the durable Wait portion can cross a
// checkpoint; normal calls are resolved before checking the slice boundary.
func (v *vmRun) dispatch(ctx context.Context, call *pyvm.Call) (err error) {
	if ctx.Err() != nil {
		return vmContextError(ctx)
	}
	if v.Pending == nil {
		if v.Limits.MaxToolCalls > 0 && v.Calls >= v.Limits.MaxToolCalls {
			return vmLimit("tool call limit exceeded")
		}
		if err := v.checkArgs(call); err != nil {
			return err
		}
		v.Calls++
	}
	obs := observation{Kind: observationTool, ToolName: call.Name, CallID: int64(v.Calls)}
	defer func() {
		if p := recover(); p != nil {
			err = &Error{Kind: KindHostFault, Status: StatusFailed, Op: "tool", Message: fmt.Sprintf("tool handler panic: %v", p)}
		}
		if v.Pending != nil {
			return
		}
		v.finishTool(call.Name, err)
	}()
	tool, ok := v.tools[call.Name]
	if !ok {
		return v.toolError(call.Name, &ToolError{Code: "tool_not_found", Message: fmt.Sprintf("unknown tool %q", call.Name)})
	}
	if v.Pending == nil {
		obs.Phase = "started"
		v.observe(obs)
		if ctx.Err() != nil {
			return vmContextError(ctx)
		}
	}
	var result Value
	if d := tool.durable; d != nil {
		if v.Pending == nil {
			start := v.call(ctx, call)
			cleanup := v.call(ctx, call)
			v.token, err = invokeTool(ctx, func() (Value, error) {
				return d.Start(ctx, start)
			}, func(token Value) {
				_ = cancelOperation(ctx, d, cleanup, token)
			})
			if err != nil {
				return v.toolError(call.Name, err)
			}
			v.Pending = &pendingOperation{Name: call.Name}
			if err := v.checkResult(v.token); err != nil {
				return err
			}
			v.token = cloneValue(v.token)
		}
		if ctx.Err() != nil {
			return vmContextError(ctx)
		}
		wait, token := v.call(ctx, call), cloneValue(v.token)
		result, err = invokeTool(ctx, func() (Value, error) {
			return d.Wait(ctx, wait, token)
		}, nil)
		if errors.Is(err, ErrPending) && ctx.Err() == nil {
			return nil
		}
	} else {
		request := v.call(ctx, call)
		result, err = invokeTool(ctx, func() (Value, error) {
			return tool.handler(ctx, request)
		}, nil)
	}
	if ctx.Err() != nil {
		return vmContextError(ctx)
	}
	if err != nil {
		return v.toolError(call.Name, err)
	}
	if err := v.checkResult(result); err != nil {
		return err
	}
	if err := v.machine.Resolve(cloneValue(result)); err != nil {
		return v.scriptError("RuntimeError", err)
	}
	v.Pending, v.token = nil, nil
	return nil
}

func (v *vmRun) finishTool(name string, err error) {
	obs := observation{Kind: observationTool, ToolName: name, CallID: int64(v.Calls), Phase: "finished"}
	var qe *Error
	if errors.As(err, &qe) {
		obs.Error = string(qe.Kind)
		if qe.Tool != nil {
			obs.Error = qe.Tool.Code
		}
	}
	v.observe(obs)
}

func cancelOperation(ctx context.Context, d *DurableTool, call ToolCall, token Value) (err error) {
	if d.Cancel == nil {
		return nil
	}
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("Cancel panic: %v", p)
		}
	}()
	// The execution context may already be cancelled. Preserve host values
	// and provide cleanup with its own deadline.
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	call.Deadline, _ = cleanup.Deadline()
	_, err = invokeTool(cleanup, func() (Value, error) {
		return nil, d.Cancel(cleanup, call, token)
	}, nil)
	return err
}
