package tmlapp

import (
	"encoding/json"
	"io"
	"strings"
	"testing"
)

func TestExportReportsLostAnswer(t *testing.T) {
	var out, diag strings.Builder
	value := json.RawMessage(`"save"`)
	if code := writeAnswer(&out, &diag, value); code != 0 || out.String() != "\"save\"\n" || diag.Len() != 0 {
		t.Fatalf("Unexpected answer %q, status %d and message %q.", out.String(), code, diag.String())
	}
	reader, writer := io.Pipe()
	_ = reader.Close()
	defer writer.Close()
	if code := writeAnswer(writer, &diag, value); code == 0 || diag.Len() == 0 {
		t.Fatalf("The app lost the answer. Got status %d and message %q.", code, diag.String())
	}
}
