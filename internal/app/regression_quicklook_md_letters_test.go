package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

func TestQuickLookMarkdownKeepsWordsThatLookLikeAgentMarks(t *testing.T) {
	m := &OS{}
	ql := &m.quickLook
	ql.open, ql.inside = true, true
	ql.look.ascii = true
	ql.textW, ql.bodyRows = 40, 6
	const text = "press x then o then v"
	ql.res = &quickLookResult{kind: "markdown", md: text}
	ql.mdLines = m.quickLookMDLayout(ql.look, ql.res, ql.textW, false)
	if !m.QuickLookCopyStart() {
		t.Fatal("Cannot start copy mode over Markdown.")
	}
	cm, _ := m.QuickLookCopy()
	cm.State = terminal.CopyModeVisualLine
	if got, ok := m.QuickLookCopyText(); !ok || got != text {
		t.Fatalf("Copied %q. Expected %q.", got, text)
	}
	mark := ckLine{segs: []ckSeg{{t: ql.look.g(ckGlyphFailed)}}}
	rows := ckCopyOf(ql.look, []ckLine{mark}, []string{"agent"}, ql.textW)
	if rows[0].cells[0].Content != " " {
		t.Fatal("The selection includes an agent status icon.")
	}
}
