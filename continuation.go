package quickpy

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"maps"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/keejkrej/quickpy/internal/bytecode"
	"github.com/keejkrej/quickpy/internal/pyvm"
)

// Bump this when the bytecode semantics or continuation schema change.
const vmVersion = "2"
const maxContinuationBytes = 16 << 20

// Only data travels between runtimes. The MAC covers the exact source, compiled
// program digest, machine image, pending token and the host's accounting.
type vmCheckpoint struct {
	Version      string
	ID           string
	Started      time.Time
	Source       string
	Filename     string
	ProgramHash  [sha256.Size]byte
	Capabilities map[string]bool // true for a durable registration
	Limits       resolvedRequest
	MaxResumes   int
	MaxMessage   int
	MaxResult    int
	MaxState     int
	Instructions uint64
	OutputBytes  int
	Calls        int
	Resumes      int
	Machine      []byte
	Pending      *pendingOperation
}

type pendingOperation struct {
	Name  string
	Token json.RawMessage
}

func capabilities(tools map[string]registeredTool) map[string]bool {
	out := make(map[string]bool, len(tools))
	for name, tool := range tools {
		out[name] = tool.durable != nil
	}
	return out
}

func programHash(p *bytecode.Program) [sha256.Size]byte {
	// Program contains only deterministic slices of data instructions.
	data, err := json.Marshal(p)
	if err != nil {
		panic(err)
	}
	return sha256.Sum256(data)
}

func continuationMAC(key, body []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("quickpy/continuation\x00"))
	mac.Write(body)
	return mac.Sum(nil)
}

func (v *vmRun) suspend() (engineResult, error) {
	if v.Instructions >= v.Limits.MaxInstructions {
		return engineResult{}, vmLimit("instruction limit exceeded")
	}
	if v.Resumes >= v.MaxResumes {
		return engineResult{}, vmLimit("resume limit exceeded")
	}
	data, err := v.machine.Snapshot()
	if err != nil {
		return engineResult{}, v.scriptError("SnapshotError", err)
	}
	if len(data) > maxContinuationBytes {
		return engineResult{}, vmLimit("continuation too large")
	}
	v.Machine = data
	if v.Resumes == 0 {
		v.ProgramHash = programHash(v.program)
		v.Capabilities = capabilities(v.tools)
	}
	if v.Pending != nil {
		v.Pending.Token, err = encodeToken(v.token)
		if err != nil {
			return engineResult{}, &Error{Kind: KindProtocolError, Op: "suspend", Cause: err}
		}
	}
	body, err := json.Marshal(v.vmCheckpoint)
	if err != nil {
		return engineResult{}, &Error{Kind: KindHostFault, Op: "suspend", Cause: err}
	}
	if len(body) > maxContinuationBytes-sha256.Size {
		return engineResult{}, vmLimit("continuation too large")
	}
	return engineResult{
		Status:       StatusSuspended,
		Continuation: append(body, continuationMAC(v.key, body)...),
	}, nil
}

// Resume continues a suspended Go VM run using the runtime's event sink.
// The original timeout includes time suspended. The registry must have the
// same names and kinds, and the host must ensure equivalent permissions.
// Continuations have a 16 MiB limit and carry an authentication tag. Their
// contents are readable. Store them privately and consume each once: replaying
// a checkpoint can repeat later side effects.
func (r *Runtime) Resume(ctx context.Context, continuation []byte, instructionSlice uint64) (handle *Execution, err error) {
	start := time.Now()
	if !r.isVM() {
		return nil, invalidRequest("resume", "continuations require the Go VM")
	}
	bad := invalidRequest("resume", "invalid or incompatible continuation")
	if len(continuation) <= sha256.Size || len(continuation) > maxContinuationBytes {
		return nil, bad
	}
	e, err := r.admit(ctx, "resume", r.opts.EventSink)
	if err != nil {
		return nil, err
	}
	// Reserve before authentication and restore. A failed validation returns
	// synchronously with no public handle; otherwise runExecution owns cleanup.
	defer func() {
		if handle == nil {
			e.cancel(nil)
			e.finish(engineResult{}, err)
			r.wg.Done()
		}
	}()
	n := len(continuation) - sha256.Size
	body := bytes.Clone(continuation[:n])
	if !hmac.Equal(continuation[n:], continuationMAC(r.opts.ContinuationKey, body)) || !utf8.Valid(body) {
		return nil, bad
	}
	v := &vmRun{key: r.opts.ContinuationKey, tools: r.snapshotTools(), slice: instructionSlice, sliceStart: start}
	if json.Unmarshal(body, &v.vmCheckpoint) != nil || !v.compatible(r) {
		return nil, bad
	}
	if v.Pending != nil && (v.Calls == 0 || !v.Capabilities[v.Pending.Name]) {
		return nil, bad
	}
	v.Resumes++
	// An abort only needs a restored machine when Cancel needs the original
	// arguments and token. Keep the owner path for normal Wait and event delivery.
	needsCleanup := v.Pending != nil && v.tools[v.Pending.Name].durable.Cancel != nil
	expired := v.Limits.Timeout > 0 && !time.Now().Before(v.Started.Add(v.Limits.Timeout))
	if !needsCleanup && (e.ctx.Err() != nil || expired) {
		return r.launchVM(e, v), nil
	}
	program, err := bytecode.Compile(v.Source)
	if err != nil || programHash(program) != v.ProgramHash {
		return nil, bad
	}
	v.machine, err = pyvm.Restore(program, v.Machine, v.Limits.MaxMemoryBytes)
	if err != nil {
		return nil, bad
	}
	v.Machine = nil
	call := v.machine.Pending()
	if (call == nil) != (v.Pending == nil) {
		return nil, bad
	}
	if call != nil {
		if call.Name != v.Pending.Name {
			return nil, bad
		}
		v.token, err = decodeToken(v.Pending.Token)
		if err != nil || v.checkResult(v.token) != nil || v.checkArgs(call) != nil {
			return nil, bad
		}
	}
	// Even when Close or the parent cancelled during validation, launch the
	// owner so any validated pending operation receives its Cancel callback.
	return r.launchVM(e, v), nil
}

func (v *vmRun) compatible(r *Runtime) bool {
	if v.Version != vmVersion || v.ID == "" || v.Started.IsZero() ||
		v.Instructions == 0 || v.Instructions >= v.Limits.MaxInstructions ||
		v.OutputBytes < 0 || v.OutputBytes > v.Limits.MaxOutputBytes ||
		v.Calls < 0 || uint64(v.Calls) > v.Instructions ||
		(v.Limits.MaxToolCalls > 0 && v.Calls > v.Limits.MaxToolCalls) ||
		v.Resumes < 0 || v.Resumes >= v.MaxResumes || v.MaxResumes != r.opts.MaxResumes ||
		v.MaxMessage != r.opts.MaxMessageBytes || v.MaxResult != r.opts.MaxToolResultBytes ||
		v.MaxState != r.opts.MaxStateBytes || !maps.Equal(v.Capabilities, capabilities(v.tools)) {
		return false
	}
	// Re-apply normal admission limits. In particular zero (unlimited) must
	// not bypass a newly configured call cap or timeout.
	resolved, err := r.resolveRequest(ExecuteRequest{
		Source: v.Source, Filename: v.Filename, Timeout: v.Limits.Timeout,
		MaxMemoryBytes: v.Limits.MaxMemoryBytes, MaxOutputBytes: v.Limits.MaxOutputBytes,
		MaxToolCalls: v.Limits.MaxToolCalls, MaxInstructions: v.Limits.MaxInstructions,
	})
	return err == nil && resolved == v.Limits
}

// JSON's default number encoding loses both large integers and the distinction
// between 1 and 1.0. Give floats an explicit exponent and decode with UseNumber.
func encodeToken(token Value) ([]byte, error) {
	v, err := tokenNumbers(cloneValue(token), 0)
	if err != nil {
		return nil, err
	}
	return json.Marshal(v)
}

func decodeToken(raw []byte) (Value, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return nil, err
	}
	return tokenNumbers(v, 0)
}

func tokenNumbers(v any, depth int) (any, error) {
	if depth > maxValueDepth {
		return nil, invalidRequest("resume", "token too deep")
	}
	var err error
	switch x := v.(type) {
	case float64:
		return json.Number(strconv.FormatFloat(x, 'e', -1, 64)), nil
	case json.Number:
		if i, e := x.Int64(); e == nil {
			return i, nil
		}
		return x.Float64()
	case []any:
		for i, child := range x {
			if x[i], err = tokenNumbers(child, depth+1); err != nil {
				return nil, err
			}
		}
	case map[string]any:
		for k, child := range x {
			if x[k], err = tokenNumbers(child, depth+1); err != nil {
				return nil, err
			}
		}
	}
	return v, nil
}
