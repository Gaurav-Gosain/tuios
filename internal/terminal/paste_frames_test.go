package terminal

import "testing"

// TestFramePastesAlwaysFrames: a window whose daemon decides the framing
// sends every paste in markers, even while its own copy of the pane says the
// mode is off.
func TestFramePastesAlwaysFrames(t *testing.T) {
	w := &Window{FramePastes: true}
	if got := string(w.PastePayload("a\x03b")); got != bracketedPasteStart+"ab"+bracketedPasteEnd {
		t.Fatalf("got %q", got)
	}
	w.FramePastes = false
	if got := string(w.PastePayload("ab")); got != "ab" {
		t.Fatalf("without FramePastes and with no terminal: got %q", got)
	}
}
