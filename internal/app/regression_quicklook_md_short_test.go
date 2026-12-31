package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

func TestQuickLookMarkdownStartsSelectionOnShortLine(t *testing.T) {
	m := &OS{}
	ql := &m.quickLook
	ql.open, ql.inside = true, true
	ql.textW, ql.bodyRows = 20, 6
	ql.res = &quickLookResult{kind: "markdown"}
	ql.mdLines = []ckLine{{segs: []ckSeg{{t: "abcdefghij"}}}, {segs: []ckSeg{{t: "cat"}}}}
	ql.cur.col = 7
	if !m.QuickLookCursorMove("line_down") || !m.QuickLookCopyStart() {
		t.Fatal("Cannot start a selection on the second line.")
	}
	cm, _ := m.QuickLookCopy()
	cm.State = terminal.CopyModeVisualChar
	cm.VisualStart = terminal.Position{X: cm.CursorX, Y: cm.CursorY}
	cm.VisualEnd = cm.VisualStart
	if s, ok := m.QuickLookCopyText(); !ok || s != "t" {
		t.Fatalf("Selection starts at (%d, %d) and contains %q. Expected t.", cm.CursorX, cm.CursorY, s)
	}
}
