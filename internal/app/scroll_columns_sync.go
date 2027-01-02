package app

import (
	"maps"
	"math"
	"slices"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/layout"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func (m *OS) scrollOpsOn() bool {
	return m.IsDaemonSession && m.DaemonClient != nil && m.DaemonClient.ScrollColumnOps()
}

func colsKey(cols []session.SerializedScrollColumn) string {
	if len(cols) == 0 {
		return ""
	}
	cols = slices.Clone(cols)
	for i := range cols {
		cols[i].Active = 0
	}
	b, err := jsonx.Marshal(cols)
	if err != nil {
		return ""
	}
	return string(b)
}

func (m *OS) noteSessionColumns(cols map[int][]session.SerializedScrollColumn) {
	m.colsSeen = make(map[int]string, len(cols))
	for ws, c := range cols {
		m.colsSeen[ws] = colsKey(c)
	}
}

func (m *OS) liveScrollColsHash(cols []layout.ScrollColumn) (treeHash128, bool) {
	h := treeHash128{a: 14695981039346656037, b: 0x6a09e667f3bcc908}
	nCols := 0
	for _, c := range cols {
		nWin := 0
		for _, intID := range c.WindowIDs {
			id := m.bspLeafIDFast(intID)
			if id == "" {
				return treeHash128{}, false
			}
			if nWin == 0 {
				h.mixU64(1)
			}
			h.mixStr(id)
			nWin++
		}
		if nWin == 0 {
			continue
		}
		h.mixU64(uint64(nWin))
		h.mixU64(math.Float64bits(c.Proportion))
		h.mixU64(uint64(c.FixedWidth))
		nCols++
	}
	if nCols == 0 {
		return treeHash128{}, false
	}
	h.mixU64(uint64(nCols))
	return h, true
}

func (m *OS) scrollColumnsUnchanged() bool {
	if len(m.pendingScrollColumns) > 0 {
		return false
	}
	if len(m.WorkspaceScrollingLayouts) == 0 {
		for _, seen := range m.colsSeen {
			if seen != "" {
				return false
			}
		}
		return true
	}
	for ws, sl := range m.WorkspaceScrollingLayouts {
		if sl == nil {
			continue
		}
		h, ok := m.liveScrollColsHash(sl.Columns)
		if !ok {
			return false
		}
		memo := findWSMemo(m.syncScratch.scrollMemo, ws)
		if memo == nil || memo.hash != h || memo.seen != m.colsSeen[ws] || memo.extra != len(m.Windows) {
			return false
		}
	}
	for ws, seen := range m.colsSeen {
		if seen != "" && m.WorkspaceScrollingLayouts[ws] == nil {
			return false
		}
	}
	return true
}

func (m *OS) sendScrollColumnOps() bool {
	if !m.AutoTiling {
		return true
	}
	if m.colsSeen == nil {
		if len(m.WorkspaceScrollingLayouts) == 0 && len(m.pendingScrollColumns) == 0 {
			return true
		}
		m.colsSeen = make(map[int]string)
	}
	if m.scrollColumnsUnchanged() {
		return true
	}
	cur := m.scrollColumnsState()
	workspaces := make([]int, 0, len(cur))
	for k := range cur {
		workspaces = append(workspaces, k)
	}
	slices.Sort(workspaces)
	for ws := range m.colsSeen {
		if _, ok := cur[ws]; !ok {
			workspaces = append(workspaces, ws)
		}
	}
	for _, ws := range workspaces {
		key := colsKey(cur[ws])
		if key != m.colsSeen[ws] {
			if err := m.DaemonClient.SendScrollColumns(ws, cur[ws]); err != nil {
				m.LogError("Failed to send the scrolling columns to the daemon: %v", err)
				return false
			}
			m.colsSeen[ws] = key
		}
		if sl := m.WorkspaceScrollingLayouts[ws]; sl != nil {
			if h, ok := m.liveScrollColsHash(sl.Columns); ok {
				m.syncScratch.scrollMemo = setWSMemo(m.syncScratch.scrollMemo, wsHashMemo{ws: ws, hash: h, seen: key, extra: len(m.Windows)})
			} else {
				m.syncScratch.scrollMemo = deleteWSMemo(m.syncScratch.scrollMemo, ws)
			}
		} else {
			m.syncScratch.scrollMemo = deleteWSMemo(m.syncScratch.scrollMemo, ws)
		}
	}
	return true
}

func (m *OS) columnsToAdopt(cols map[int][]session.SerializedScrollColumn) map[int][]session.SerializedScrollColumn {
	if m.colsSeen == nil {
		m.colsSeen = make(map[int]string)
	}
	cur := m.scrollColumnsState()
	out := make(map[int][]session.SerializedScrollColumn, len(cols))
	for ws, c := range cols {
		key := colsKey(c)
		mine := colsKey(cur[ws])
		if mine != m.colsSeen[ws] && mine != key {
			continue
		}
		m.colsSeen[ws] = key
		if mine == key {
			continue
		}
		out[ws] = c
	}
	return out
}

func (m *OS) noteDerivedColumns(adopted map[int][]session.SerializedScrollColumn) {
	if len(adopted) == 0 {
		return
	}
	cur := m.scrollColumnsState()
	for ws, theirs := range adopted {
		if samePanes(cur[ws], theirs) {
			m.colsSeen[ws] = colsKey(cur[ws])
		}
	}
}

func samePanes(a, b []session.SerializedScrollColumn) bool {
	set := func(cols []session.SerializedScrollColumn) map[string]bool {
		out := map[string]bool{}
		for _, c := range cols {
			for _, id := range c.Windows {
				out[id] = true
			}
		}
		return out
	}
	return maps.Equal(set(a), set(b))
}
