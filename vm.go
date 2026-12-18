package quickpy

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/keejkrej/quickpy/internal/bytecode"
	"github.com/keejkrej/quickpy/internal/pyvm"
)

type vmEngine struct{}

func (vmEngine) Close(context.Context) error { return nil }

// One execution goroutine owns this state until it finishes or suspends.
type vmRun struct {
	vmCheckpoint
	program    *bytecode.Program
	machine    *pyvm.Machine
	initial    Value
	token      Value
	slice      uint64
	sliceStart time.Time
	key        []byte
	tools      map[string]registeredTool
	observe    func(observation)
}

func (r *Runtime) executeVM(ctx context.Context, req ExecuteRequest, limits resolvedRequest, tools map[string]registeredTool, sink func(Event)) (*Execution, error) {
	e, err := r.admit(ctx, "execute", sink)
	if err != nil {
		return nil, err
	}
	v := &vmRun{
		vmCheckpoint: vmCheckpoint{
			Version: vmVersion, ID: "vm-" + rand.Text(), Started: time.Now().UTC(),
			Source: req.Source, Filename: req.Filename, Limits: limits,
			MaxResumes: r.opts.MaxResumes, MaxMessage: r.opts.MaxMessageBytes,
			MaxResult: r.opts.MaxToolResultBytes, MaxState: r.opts.MaxStateBytes,
		},
		tools: tools, key: r.opts.ContinuationKey,
		initial: cloneValue(req.InitialState), slice: req.InstructionSlice,
	}
	return r.launchVM(e, v), nil
}

func (r *Runtime) validateVMInput(req ExecuteRequest) error {
	// The checkpoint carries source as JSON. Invalid UTF-8 would silently
	// change during encoding and could recompile to a different program.
	if !utf8.ValidString(req.Source) {
		return invalidRequest("execute", "source must be valid UTF-8")
	}
	if !utf8.ValidString(req.Filename) || len(req.Filename) > r.opts.MaxMessageBytes-len(req.Source) {
		return invalidRequest("execute", "invalid or oversized filename")
	}
	if req.InitialState != nil {
		limit := min(r.opts.MaxStateBytes, r.opts.MaxMessageBytes-len(req.Filename)-len(req.Source))
		if err := vmValue(req.InitialState, limit, "initial state"); err != nil {
			return invalidRequest("execute", err.Error())
		}
	}
	return nil
}

func (r *Runtime) launchVM(e *Execution, v *vmRun) *Execution {
	e.id = v.ID
	e.maxOutputBytes = v.Limits.MaxOutputBytes
	e.outputBytes = v.OutputBytes
	v.observe = e.observe
	go r.runExecution(e, engineRequest{VM: v})
	return e
}

func (vmEngine) Execute(ctx context.Context, req engineRequest) (res engineResult, err error) {
	v := req.VM
	start := v.sliceStart
	if start.IsZero() {
		start = time.Now()
	}
	if v.Limits.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, v.Started.Add(v.Limits.Timeout))
		defer cancel()
	}
	defer func() {
		if p := recover(); p != nil {
			err = &Error{Kind: KindHostFault, Op: "execute", Message: fmt.Sprintf("host panic: %v", p)}
		}
		if ctx.Err() != nil {
			err = vmContextError(ctx)
		}
		if err != nil && v.Pending != nil {
			d := v.tools[v.Pending.Name].durable
			if d.Cancel != nil {
				call := v.call(ctx, v.machine.Pending())
				if cleanupErr := cancelOperation(ctx, d, call, v.token); cleanupErr != nil {
					err = errors.Join(err, fmt.Errorf("durable cancellation: %w", cleanupErr))
				}
			}
			v.finishTool(v.Pending.Name, err)
		}
		res.Duration = time.Since(start)
		res.Guest = GuestInfo{Engine: "quickpy", Version: vmVersion}
		res.Instructions = v.Instructions
		res.ToolCalls = v.Calls
	}()
	if ctx.Err() != nil {
		return res, vmContextError(ctx)
	}
	if v.machine == nil {
		if v.Resumes > 0 {
			// Restore was skipped for an expired deadline. A wall clock
			// adjustment must never restart this run from its source.
			return res, &Error{Kind: KindTimedOut, Status: StatusTimedOut, Op: "execute", Cause: context.DeadlineExceeded}
		}
		v.program, err = bytecode.Compile(v.Source)
		if err != nil {
			return res, v.scriptError("SyntaxError", err)
		}
		v.machine, err = pyvm.New(v.program, v.initial, v.Limits.MaxMemoryBytes)
		if err != nil {
			return res, v.scriptError("RuntimeError", err)
		}
	} else if v.Pending != nil {
		if err := v.dispatch(ctx, v.machine.Pending()); err != nil {
			return res, err
		}
		if v.Pending != nil {
			return v.suspend()
		}
	}

	base := v.Instructions
	for {
		if ctx.Err() != nil {
			return res, vmContextError(ctx)
		}
		if v.Instructions >= v.Limits.MaxInstructions {
			return res, vmLimit("instruction limit exceeded")
		}
		if v.slice != 0 && v.Instructions-base >= v.slice {
			return v.suspend()
		}
		v.Instructions++
		ev, err := v.machine.Step()
		if err != nil {
			return res, v.scriptError("RuntimeError", err)
		}
		if ev.Text != "" {
			v.observe(observation{Kind: observationText, Text: ev.Text})
			if len(ev.Text) > v.Limits.MaxOutputBytes-v.OutputBytes {
				return res, vmLimit("output limit exceeded")
			}
			v.OutputBytes += len(ev.Text)
		}
		if ev.Call != nil {
			if err := v.dispatch(ctx, ev.Call); err != nil {
				return res, err
			}
			if v.Pending != nil {
				return v.suspend()
			}
		}
		if ev.Done {
			if err := vmValue(ev.Value, v.MaxMessage, "return value"); err != nil {
				return res, err
			}
			res.Value = ev.Value
			res.State, res.StateWritten = v.machine.State()
			if res.StateWritten {
				if err := vmValue(res.State, v.MaxState, "state"); err != nil {
					return engineResult{}, err
				}
			}
			res.Status = StatusCompleted
			return res, nil
		}
	}
}

func vmContextError(ctx context.Context) *Error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return &Error{Kind: KindTimedOut, Status: StatusTimedOut, Op: "execute", Cause: ctx.Err()}
	}
	return &Error{Kind: KindCancelled, Status: StatusCancelled, Op: "execute", Cause: ctx.Err()}
}

func vmLimit(msg string) *Error {
	return &Error{Kind: KindLimitExceeded, Status: StatusLimitExceeded, Op: "execute", Message: msg}
}

func (v *vmRun) scriptError(typ string, err error) *Error {
	if errors.Is(err, pyvm.ErrLimit) {
		return vmLimit(err.Error())
	}
	info := &ScriptErrorInfo{Filename: v.Filename, Type: typ, Message: err.Error()}
	fmt.Sscanf(info.Message, "line %d", &info.Line)
	return &Error{Kind: KindScriptError, Status: StatusFailed, Op: "execute", Message: info.Message, Script: info, Cause: err}
}

func vmValue(value Value, limit int, what string) error {
	budget := valueBudget{nodes: 1 << 20, bytes: limit}
	if err := budget.check(value, 0); err != nil {
		if errors.Is(err, errValueSize) {
			return vmLimit(what + " exceeds size limit")
		}
		return &Error{Kind: KindProtocolError, Status: StatusFailed, Op: "execute", Message: "invalid " + what, Cause: err}
	}
	return nil
}
