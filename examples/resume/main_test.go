package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"testing"
)

// Run the example directly in child processes, without the test runner's
// PASS line contaminating the binary continuation on stdout.
func TestMain(m *testing.M) {
	if len(os.Args) == 2 && (os.Args[1] == "start" || os.Args[1] == "resume") {
		main()
		return
	}
	os.Exit(m.Run())
}

func TestResumeAcrossProcesses(t *testing.T) {
	secret := make([]byte, 32)
	rand.Read(secret)
	t.Setenv("QUICKPY_CONTINUATION_KEY", hex.EncodeToString(secret))

	invoke := func(mode string, input []byte) ([]byte, string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), os.Args[0], mode)
		cmd.Stdin = bytes.NewReader(input)
		var log bytes.Buffer
		cmd.Stderr = &log
		output, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s: %v\n%s", mode, err, &log)
		}
		return output, log.String()
	}

	continuation, startLog := invoke("start", nil)
	var key, receipt string
	if _, err := fmt.Sscanf(startLog, "start key=%q receipt=%q", &key, &receipt); err != nil || key == "" || receipt == "" {
		t.Fatalf("missing call key or receipt: %q", startLog)
	}
	job := fmt.Sprintf("key=%q receipt=%q\n", key, receipt)
	if startLog != "start "+job+"wait "+job {
		t.Fatalf("expected one start and one wait for the same job, got %q", startLog)
	}

	output, resumeLog := invoke("resume", continuation)
	if resumeLog != "wait "+job {
		t.Fatalf("expected only a wait for the original job, got %q", resumeLog)
	}
	if want := "order 42: printed job " + receipt + "\n"; string(output) != want {
		t.Fatalf("result = %q, want %q", output, want)
	}
}
