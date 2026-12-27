package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestReadAgentDraftWait(t *testing.T) {
	var b bytes.Buffer
	if err := printReadAgent(&b, []byte(`{"state":"idle","wait":{"code":"prompt_box_text","since":100000000}}`), "", false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "waits: text in the prompt box since ") {
		t.Fatal(b.String())
	}
}

func TestReadAgentSmallPaneWait(t *testing.T) {
	var b bytes.Buffer
	if err := printReadAgent(&b, []byte(`{"state":"idle","wait":{"code":"pane_too_small","since":100000000}}`), "", false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "waits: pane too small since ") {
		t.Fatal(b.String())
	}
}
