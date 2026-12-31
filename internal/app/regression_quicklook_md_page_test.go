package app

import "testing"

func TestQuickLookMarkdownHalfPageSkipsImageOneRowAtATime(t *testing.T) {
	for _, n := range []int{10, 13} {
		m := &OS{}
		ql := &m.quickLook
		ql.open, ql.inside = true, true
		ql.textW, ql.bodyRows = 40, 10
		ql.res = &quickLookResult{kind: "markdown"}
		ql.mdLines = make([]ckLine, n)
		for i := 1; i <= 6; i++ {
			ql.mdLines[i].hit = "qimg:photo"
		}
		if !m.QuickLookCursorMove("half_down") || ql.cur.line != 7 {
			t.Fatalf("Half a page down in %d rows reached row %d. Expected 7.", n, ql.cur.line)
		}
		if !m.QuickLookCursorMove("half_up") || ql.cur.line != 0 {
			t.Fatalf("Half a page up in %d rows reached row %d. Expected 0.", n, ql.cur.line)
		}
	}
}
