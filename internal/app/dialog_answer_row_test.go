package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	kcell "tuios.dev/cell"
	"tuios.dev/ui/token"
)

// TestSelectedAnswerStandsOut: in every look, the selected answer of a dialog
// is on its own ground and has a mark, so bold text is not the only sign.
func TestSelectedAnswerStandsOut(t *testing.T) {
	prev := chromekit.CurrentLook()
	t.Cleanup(func() { chromekit.SetLook(prev) })
	for _, sel := range []token.Select{token.SelectDefault, token.SelectFill, token.SelectBar, token.SelectText, token.SelectPill} {
		look := prev
		look.Select = sel
		chromekit.SetLook(look)
		m, _ := sectionsTestOS(t, 120, 30)
		pal := m.overlayUI()
		for name, row := range map[string]func(on bool) string{
			"answer":      func(on bool) string { return dialogAnswerRow("Go", on, false, 30, pal) },
			"destructive": func(on bool) string { return dialogAnswerRow("Go", on, true, 30, pal) },
			"file": func(on bool) string {
				m.filePrompt.List.Cursor = map[bool]int{true: 1, false: 0}[on]
				return m.fileConfirmRow(1, 30, pal)
			},
			"copy": func(on bool) string {
				d := &copyDialog{rows: []string{"Go", "Stay"}}
				d.list.Cursor = map[bool]int{true: 1, false: 0}[on]
				return m.copyDialogRow(d, 1, 30, pal)
			},
		} {
			on, off := cellsOf(row(true)), cellsOf(row(false))
			if a, b := on.Tab.StyleOf(on.At(29, 0).Style).Bg, off.Tab.StyleOf(off.At(29, 0).Style).Bg; a == b {
				t.Errorf("look %d, %s row: the selected row is on the same ground as the others", sel, name)
			}
			if a, b := on.Tab.Text(on.At(0, 0)), off.Tab.Text(off.At(0, 0)); a == b {
				t.Errorf("look %d, %s row: the selected row has no mark, both start with %q", sel, name, a)
			}
		}
	}
}

func cellsOf(row string) *kcell.Buffer {
	b := kcell.NewBuffer(30, 1, nil)
	b.Parse(0, 0, row, 0)
	return b
}
