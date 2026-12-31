package main

import (
	"encoding/json"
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

func TestRunJSONExitCode(t *testing.T) {
	for _, tc := range []struct {
		raw    string
		status int
	}{
		{`{"exit_code":7,"output":"example"}`, 7},
		{`{"exit_code":0,"output":"example"}`, 0},
		{`{"output":"example"}`, 1},
	} {
		var err error
		out := captureStdout(t, func() { err = printRunJSON([]byte(tc.raw)) })
		var got map[string]any
		if e := json.Unmarshal([]byte(out), &got); e != nil {
			t.Fatal(e)
		}
		if exitStatus(err) != tc.status || got["success"] != (tc.status == 0) || got["output"] != "example" {
			t.Errorf("For %s, got %s and error %v. Expected status %d.", tc.raw, out, err, tc.status)
		}
		if tc.status == 7 && got["exit_code"] != float64(7) {
			t.Errorf("Missing exit code in %s", out)
		}
	}
}
