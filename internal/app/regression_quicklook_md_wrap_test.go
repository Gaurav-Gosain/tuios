package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

func TestQuickLookMarkdownSelectionPreservesWordBoundaries(t *testing.T) {
	for _, text := range []string{"red yellow", "abcdefgh ij", "abcdefghijkl", "1234567界abc", "two short paragraphs"} {
		m := &OS{}
		ql := &m.quickLook
		ql.open, ql.inside = true, true
		ql.textW, ql.bodyRows = 8, 8
		ql.res = &quickLookResult{kind: "markdown", md: text}
		ql.mdLines = m.quickLookMDLayout(ql.look, ql.res, ql.textW, false)
		if len(ql.mdLines) < 2 || !m.QuickLookCopyStart() {
			t.Fatalf("Cannot select wrapped text %q.", text)
		}
		cm, _ := m.QuickLookCopy()
		cm.State = terminal.CopyModeVisualLine
		cm.VisualEnd.Y = len(ql.mdLines) - 1
		if got, ok := m.QuickLookCopyText(); !ok || got != text {
			t.Fatalf("Mouse selection contains %q. Expected %q.", got, text)
		}
		read := m.QuickLookCopyReader()
		if read == nil || read(cm.VisualStart, cm.VisualEnd, true, false) != text {
			t.Fatalf("The keyboard selection changes %q.", text)
		}
	}
	m := &OS{}
	m.quickLook.copy = newQuickLookCopy([]string{"plain"}, 8, 2, false)
	if m.QuickLookCopyReader() != nil {
		t.Fatal("Plain text must use its own copy grid.")
	}
}
