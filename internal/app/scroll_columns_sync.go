package app

import (
	"maps"
	"slices"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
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

func (m *OS) sendScrollColumnOps() bool {
	if !m.AutoTiling {
		return true
	}
	if m.colsSeen == nil {
		m.colsSeen = make(map[int]string)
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
		if key == m.colsSeen[ws] {
			continue
		}
		if err := m.DaemonClient.SendScrollColumns(ws, cur[ws]); err != nil {
			m.LogError("Failed to send the scrolling columns to the daemon: %v", err)
			return false
		}
		m.colsSeen[ws] = key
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
