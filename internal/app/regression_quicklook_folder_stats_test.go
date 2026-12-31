package app

import "testing"

func TestQuickLookClearsOldSizesBeforeTheNextFolderDraws(t *testing.T) {
	m := &OS{Width: 160, Height: 45}
	first := &quickLookResult{kind: "dir", target: quickLookTarget{path: "/one", dir: true}}
	next := &quickLookResult{kind: "dir", target: quickLookTarget{path: "/two", dir: true}, folder: fileListing{Entries: []fileEntry{{Name: "report"}}}}
	ql := &m.quickLook
	ql.open, ql.res, ql.target = true, next, next.target
	ql.dirStatsFor, ql.dirStatOut = first, true
	ql.dirStats = map[string]quickLookStat{"report": {known: true, size: 100}}
	if m.quickLookDirStatsRead() != nil || ql.dirStatsFor != next || ql.dirStats["report"].known {
		t.Fatal("The previous folder still supplies the size for report.")
	}
	m.applyQuickLookStats(quickLookStatsMsg{res: first, stats: map[string]quickLookStat{"report": {known: true, size: 200}}})
	if ql.dirStats["report"].known || m.quickLookDirStatsRead() == nil {
		t.Fatal("A late reply replaces or blocks the next folder's sizes.")
	}
	m.applyQuickLookStats(quickLookStatsMsg{res: next, stats: map[string]quickLookStat{"report": {known: true, size: 300}}})
	if ql.dirStats["report"].size != 300 {
		t.Fatal("Quick Look did not accept the new size.")
	}
}
