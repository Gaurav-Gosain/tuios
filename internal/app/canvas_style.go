package app

import (
	kcell "tuios.dev/cell"
)

type frameStyles struct {
	ground styleMap[string]
}

const maxFrameStyles = 60000

func (m *OS) frameTable() *kcell.Table {
	if m.frameTab == nil {
		m.frameTab = kcell.NewTable()
	}
	if t := m.frameTab; t.Styles() > maxFrameStyles || t.Full() {
		t.Reset()
		m.kept.valid = false
		m.direct.draws = nil
		m.directHold.saved, m.directHold.drawn = nil, false
	}
	return m.frameTab
}

type styleMapBase struct {
	tab *kcell.Table
	gen uint32
	ids []uint16
}

func (m *styleMapBase) id(src uint16, fn func(*kcell.Style)) uint16 {
	if int(src) >= len(m.ids) {
		m.ids = append(m.ids, make([]uint16, int(src)+64-len(m.ids))...)
	}
	if v := m.ids[src]; v != 0 {
		return v - 1
	}
	st := m.tab.StyleOf(src)
	fn(&st)
	v := m.tab.Style(st)
	m.ids[src] = v + 1
	return v
}

type styleMap[K comparable] struct {
	styleMapBase
	key K
}

func (m *styleMap[K]) at(tab *kcell.Table, key K) {
	if m.tab != tab || m.gen != tab.Gen() || m.key != key {
		m.tab, m.gen, m.key = tab, tab.Gen(), key
		clear(m.ids)
	}
}

func (m *OS) textFrame(frame string) *kcell.Buffer {
	tab := m.frameTable()
	w, h := max(m.GetRenderWidth(), 1), max(m.GetRenderHeight(), 1)
	b := m.textCells
	if b == nil || b.Tab != tab {
		b = kcell.NewBuffer(w, h, tab)
		m.textCells = b
	} else {
		b.Resize(w, h)
	}
	b.Clear()
	b.Parse(0, 0, frame, 0)
	return b
}

func (c *frameCanvas) styleOf(x, y int) kcell.Style {
	return c.Tab.StyleOf(c.Row(y)[x].Style)
}
