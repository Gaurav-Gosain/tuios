package main

import (
	"errors"
	"io"
	"testing"
)

func TestRunExitsNonZeroWithoutAStatus(t *testing.T) {
	err := printRunResult(io.Discard, io.Discard, []byte(`{"window":"build","cmdline":"true","output":"","command_seq":1}`))
	var se *statusError
	if !errors.As(err, &se) || se.ExitStatus() == 0 {
		t.Fatalf("printRunResult with no exit_code = %v, want a non-zero status", err)
	}
}
