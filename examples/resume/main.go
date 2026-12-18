// Command resume hands a pending print job from one process to another.
// Run from the repository root with a shared secret for both processes:
//
//	export QUICKPY_CONTINUATION_KEY=$(openssl rand -hex 32)
//	go run ./examples/resume start | go run ./examples/resume resume
//
// Only the continuation travels over the pipe. The resumed Python function
// uses its saved prefix to print "order 42: printed job <receipt>". On stderr,
// look for one start and two waits with the same call key and public receipt.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"os"

	"github.com/keejkrej/quickpy"
)

func main() {
	if len(os.Args) != 2 || (os.Args[1] != "start" && os.Args[1] != "resume") {
		fmt.Fprintln(os.Stderr, "usage: resume start|resume")
		os.Exit(2)
	}
	if err := run(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(mode string) error {
	key, err := hex.DecodeString(os.Getenv("QUICKPY_CONTINUATION_KEY"))
	if err != nil || len(key) < 32 {
		return fmt.Errorf("set QUICKPY_CONTINUATION_KEY to at least 32 random bytes encoded as hex")
	}
	ctx := context.Background()
	rt, err := quickpy.New(quickpy.RuntimeOptions{
		MaxMemoryBytes:  16 << 20,
		MaxExecutions:   1,
		ContinuationKey: key,
	})
	if err != nil {
		return err
	}
	defer rt.Close(ctx)

	// Mock a print service that finishes between processes. A real service
	// would deduplicate submissions by call.Key and look up jobs by receipt.
	printer := quickpy.DurableTool{
		Start: func(_ context.Context, call quickpy.ToolCall) (quickpy.Value, error) {
			receipt := rand.Text()
			fmt.Fprintf(os.Stderr, "start key=%q receipt=%q\n", call.Key, receipt)
			return receipt, nil
		},
		Wait: func(_ context.Context, call quickpy.ToolCall, receipt quickpy.Value) (quickpy.Value, error) {
			fmt.Fprintf(os.Stderr, "wait key=%q receipt=%q\n", call.Key, receipt)
			if mode == "start" {
				return nil, quickpy.ErrPending
			}
			return fmt.Sprintf("printed job %s", receipt), nil
		},
		Cancel: func(context.Context, quickpy.ToolCall, quickpy.Value) error { return nil },
	}
	if err := rt.RegisterDurableTool("print_label", printer); err != nil {
		return err
	}

	var execution *quickpy.Execution
	if mode == "start" {
		execution, err = rt.Execute(ctx, quickpy.ExecuteRequest{
			Filename: "main.py",
			Source: `import quickpy

async def label(order):
    prefix = "order " + order + ": "
    job = await quickpy.tools.print_label(order=order)
    return prefix + job

return await label("42")
`,
		})
	} else {
		continuation, readErr := io.ReadAll(os.Stdin)
		if readErr != nil {
			return readErr
		}
		execution, err = rt.Resume(ctx, continuation, 0)
	}
	if err != nil {
		return err
	}
	result, err := execution.Wait(ctx)
	if err != nil {
		return err
	}
	if mode == "start" {
		if result.Status != quickpy.StatusSuspended || len(result.Continuation) == 0 {
			return fmt.Errorf("expected a suspended job with a continuation, got %s", result.Status)
		}
		_, err = os.Stdout.Write(result.Continuation)
		return err
	}
	if result.Status != quickpy.StatusCompleted {
		return fmt.Errorf("expected a completed job, got %s", result.Status)
	}
	_, err = fmt.Fprintln(os.Stdout, result.Value)
	return err
}
