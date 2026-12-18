// Package quickpy provides an embeddable Python subset with a Go bytecode VM
// and an optional WASM guest.
package quickpy

import (
	"context"
	"time"
)

// Value is a JSON-like value: nil, bool, int64, float64, string, []any, or
// map[string]any. It is not a generic escape hatch for arbitrary Go values.
type Value any

// ArtifactSource identifies the compiled guest artifact. Set exactly one of
// Path or Bytes.
//
// Bytes is copied by New, so the caller may reuse or mutate the slice after New
// returns. The bytes are compiled directly from memory; no temporary file is
// created and no writable TMPDIR is required.
type ArtifactSource struct {
	Path  string
	Bytes []byte
}

// RuntimeOptions configures a Runtime.
//
// MaxMemoryBytes and MaxExecutions are required and must be positive. Zero
// numeric limits select the documented defaults. MaxToolCalls == 0 explicitly
// means no tool-call cap; set it to a positive value to enable the cap.
//
// MaxMemoryBytes caps logical guest memory in the VM and linear memory for
// WASM. The Go process may use more. ExecuteRequest.MaxMemoryBytes must be
// zero (inherit) or exactly equal to this value.
type RuntimeOptions struct {
	// Omit Artifact for the Go VM. An explicit path or byte slice selects WASM.
	Artifact ArtifactSource

	MaxMemoryBytes int64
	MaxExecutions  int

	// VM timeouts include time spent suspended.
	DefaultTimeout time.Duration

	MaxSourceBytes         int
	MaxMessageBytes        int
	MaxOutputBytes         int
	MaxToolResultBytes     int
	MaxStateBytes          int
	MaxToolCalls           int
	MaxConcurrentToolCalls int
	MaxPendingCalls        int
	MaxResumes             int

	// MaxInstructions limits VM instructions across all slices (default 1,000,000).
	MaxInstructions uint64
	// ContinuationKey authenticates VM continuations. By default all runtimes
	// in this process share one random key. To resume across processes, supply
	// the same secret of at least 32 random bytes, scoped to one trust domain.
	// New copies it. Both VM options are unsupported with a WASM artifact.
	ContinuationKey []byte

	EventSink func(Event)
}

// ExecuteRequest is one execution request.
//
// A zero per-execution limit inherits the runtime value. Positive values may
// only tighten the runtime ceiling. MaxMemoryBytes is the exception: the
// current engine enforces only the runtime-level cap, so a nonzero
// MaxMemoryBytes must equal RuntimeOptions.MaxMemoryBytes. Any other value is
// rejected with InvalidRequest before admission.
type ExecuteRequest struct {
	Source       string
	Filename     string
	InitialState Value
	Timeout      time.Duration

	MaxMemoryBytes  int64
	MaxOutputBytes  int
	MaxToolCalls    int
	MaxInstructions uint64
	// InstructionSlice suspends the VM after this many instructions. Zero runs
	// until completion, a pending tool, or a hard limit.
	InstructionSlice uint64

	EventSink func(Event)
}

// ToolHandler is a host capability callable from the guest.
type ToolHandler func(ctx context.Context, call ToolCall) (Value, error)

// DurableTool starts an operation and returns a JSON-like token. Wait receives
// the same token on each attempt and may return ErrPending to suspend the VM.
// Optional Cancel cleans up an outstanding operation if execution aborts.
// It receives a separate cleanup context and may overlap a cancelled Wait.
// Callbacks must honor their contexts. Use ToolCall.Key for idempotency.
type DurableTool struct {
	Start  func(context.Context, ToolCall) (Value, error)
	Wait   func(context.Context, ToolCall, Value) (Value, error)
	Cancel func(context.Context, ToolCall, Value) error
}

// ToolCall is one guest tool request.
type ToolCall struct {
	// Key identifies a logical VM call across suspensions. Empty for WASM.
	Key         string
	Name        string
	Args        Value
	ExecutionID string
	Deadline    time.Time
}

// ToolError is a structured, guest-safe tool failure.
type ToolError struct {
	Code    string
	Message string
}

func (e *ToolError) Error() string {
	if e == nil {
		return "<nil>"
	}
	return e.Code + ": " + e.Message
}

// Status is the terminal status of an execution.
type Status string

const (
	StatusCompleted     Status = "completed"
	StatusFailed        Status = "failed"
	StatusCancelled     Status = "cancelled"
	StatusTimedOut      Status = "timed_out"
	StatusLimitExceeded Status = "limit_exceeded"
	StatusStalled       Status = "stalled"
	StatusSuspended     Status = "suspended"
)

// Result is the outcome of one execution handle. VM Outputs and Duration
// cover this slice; Instructions and ToolCalls are cumulative for the run.
type Result struct {
	ExecutionID  string
	Status       Status
	Outputs      []Event
	State        Value
	StateWritten bool
	ToolCalls    int
	Instructions uint64
	Value        Value  // Final VM value on success.
	Continuation []byte // Opaque; present only for StatusSuspended. See Resume.
	Duration     time.Duration
	Guest        GuestInfo
}

// HasState reports whether the execution committed a state write.
func (r Result) HasState() bool { return r.StateWritten }

// GuestInfo identifies the guest engine for one execution.
//
// For WASM, Engine and Version come from ABI 0.4 guest identity metadata. If an
// artifact omits the version, Version is "unknown" rather than blank.
type GuestInfo struct {
	Engine          string
	Version         string
	ProtocolVersion string
	ABIVersion      uint32
	Imports         []Import
}

// Import is one artifact import discovered at compile time.
type Import struct {
	Kind   string
	Module string
	Name   string
}
