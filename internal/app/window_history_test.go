package app

import (
	"strconv"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

func TestWindowHistoryAfterUpgrade(t *testing.T) {
	pane := func(n int) *terminal.Window {
		w := newTestWindow(t, "hidden", 60, 14)
		if _, ok := w.Terminal.ScrollbackBase(); !ok {
			t.Skip("history has no row numbers")
		}
		w.Workspace = 2
		w.SetScrollbackMaxLines(50)
		for i := range n {
			w.WriteOutput([]byte(strconv.Itoa(i) + "\r\n"))
		}
		return w
	}
	w := pane(100)
	m := newTestOS(w)
	m.CurrentWorkspace = 1
	m.Windows = append(m.Windows, newTestWindow(t, "closed", 60, 14))
	w.EnterCopyModeImplicit()
	w.ScrollbackOffset = 35
	cm := w.CopyMode
	cm.ScrollOffset = 35
	cm.State = terminal.CopyModeVisualLine
	cm.VisualStart = terminal.Position{Y: 17}
	cm.VisualEnd = terminal.Position{X: 1, Y: 19}
	cm.CursorY = 4
	cm.Marks = map[rune]terminal.Position{'a': {Y: 18}, 'b': {Y: 5}}
	w.RecordScrollAnchor()
	top := w.TopRowNumber() - 35
	selected := func(w *terminal.Window) string {
		var b strings.Builder
		w.AppendScrollbackSelection(&b, w.CopyMode.VisualStart.Y, 0, w.CopyMode.VisualEnd.Y, -1)
		return b.String()
	}
	want := selected(w)
	for _, rebuild := range []bool{true, false} {
		for _, more := range []int{10, 18} {
			after := pane(100 + more)
			next := newTestOS(after)
			next.CurrentWorkspace = 1
			if rebuild {
				next.putPaneScrolls(m.paneScrolls())
				next.putCopyModes(m.copyModes())
			} else {
				next.TakeWindowState(m.WindowState())
			}
			after.ApplyScrollAnchor()
			if !after.InImplicitCopyMode() || after.TopRowNumber()-after.ScrollbackOffset != max(top, after.TopRowNumber()-50) {
				t.Errorf("rebuild %t: wrong wheel position %d after %d rows", rebuild, after.ScrollbackOffset, more)
			}
			if more == 10 && (!after.HasSelection() || selected(after) != want) || more == 18 && after.HasSelection() {
				t.Errorf("rebuild %t: selection active %t after %d rows", rebuild, after.HasSelection(), more)
			}
			after.CopyMode.RebaseMarks(after.TopRowNumber() - after.ScrollbackLen())
			if marks := after.CopyMode.Marks; len(marks) != 1 || marks['a'].Y != 18-more {
				t.Errorf("rebuild %t: wrong marks %v after %d rows", rebuild, marks, more)
			}
		}
	}
}
