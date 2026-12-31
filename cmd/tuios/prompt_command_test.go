package main

import (
	"errors"
	"io"
	"testing"
)

func TestPromptWriteFailure(t *testing.T) {
	reader, out := io.Pipe()
	_ = reader.Close()
	defer out.Close()
	for _, raw := range []string{
		`{"status":"answered","value":"text"}`,
		`{"status":"answered","ids":["a","b"]}`,
		`{"status":"answered","other":"new"}`,
	} {
		for _, asJSON := range []bool{false, true} {
			err := printPrompt(out, io.Discard, []byte(raw), asJSON)
			if !errors.Is(err, io.ErrClosedPipe) {
				t.Fatalf("printPrompt(%s, json=%t) returned %v", raw, asJSON, err)
			}
		}
	}
}
