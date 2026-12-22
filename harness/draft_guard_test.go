package harness

import "testing"

func TestCodexKeepsDraftAboveFaintMarker(t *testing.T) {
	r := testRegistry(t)

	tail := []string{
		"› rm -rf /tmp/user-draft-not-ready",
		"  still editing this command",
		"› faint hint line in footer",
	}

	shown := []string{
		"› rm -rf /tmp/user-draft-not-ready",
		"  still editing this command",
		"›",
	}
	draft, known := r.BoxDraft("codex", tail, shown)
	if !known || !draft {
		t.Errorf("BoxDraft(codex) reported draft=%v known=%v for a screen containing a live user draft above a faint '›' line (expected draft=true, known=true)", draft, known)
	}
}
