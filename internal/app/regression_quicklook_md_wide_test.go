package app

import "testing"

func TestQuickLookMarkdownMovesAcrossWideCharacters(t *testing.T) {
	m := &OS{}
	ql := &m.quickLook
	ql.open, ql.inside = true, true
	ql.textW, ql.bodyRows = 20, 6
	ql.res = &quickLookResult{kind: "markdown"}
	ql.mdLines = []ckLine{{segs: []ckSeg{{t: "a界b語"}}}}
	for _, step := range []struct {
		act  string
		want int
	}{
		{"column_right", 1}, {"column_right", 3}, {"column_right", 4}, {"column_right", 4},
		{"column_left", 3}, {"column_left", 1}, {"column_left", 0},
	} {
		if !m.QuickLookCursorMove(step.act) || ql.cur.col != step.want {
			t.Fatalf("%s moved to column %d. Expected %d.", step.act, ql.cur.col, step.want)
		}
	}
	if !m.QuickLookCursorAt(3, 1) || ql.cur.col != 1 {
		t.Fatalf("A click on the second cell of 界 selected column %d. Expected 1.", ql.cur.col)
	}
}
