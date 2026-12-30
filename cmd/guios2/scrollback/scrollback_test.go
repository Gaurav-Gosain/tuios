package scrollback

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseAndFilterLines(t *testing.T) {
	raw := json.RawMessage(`{"type":"pane_content","content":"alpha line\nBeta error here\ngamma ok\n"}`)
	lines := ParseLines(raw)
	if len(lines) != 3 {
		t.Fatalf("expected 3 lines, got %d", len(lines))
	}
	if lines[0].Num != 1 || lines[0].Text != "alpha line" {
		t.Fatalf("unexpected line 1: %+v", lines[0])
	}
	b := New(Options{
		Capture: func(session, pane string, commands, lines int, done func(json.RawMessage, error)) {
			done(raw, nil)
		},
	})
	b.Show("sess-1", "pane-1", "shell")
	if !b.Open.Peek() {
		t.Fatalf("expected browser to be open")
	}
	if len(b.Filtered()) != 3 {
		t.Fatalf("expected 3 unfiltered lines, got %d", len(b.Filtered()))
	}
	b.Query.Set("ERROR")
	vis := b.Filtered()
	if len(vis) != 1 || vis[0].Num != 2 {
		t.Fatalf("expected line 2 to match case-insensitive search, got %+v", vis)
	}
	if !strings.Contains(b.FilteredText(), "Beta error here") {
		t.Fatalf("unexpected filtered text: %q", b.FilteredText())
	}
	b.Close()
	if b.Open.Peek() {
		t.Fatalf("expected browser to close")
	}
}
