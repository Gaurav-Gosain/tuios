package app

import (
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	kcell "tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/kit"
)

type kitPaletteState struct {
	p      kit.Palette
	items  []CommandPaletteItem
	keys   []string
	count  string
	hints  []kit.Hint
	groups []string
}

func (s *kitPaletteState) match(_ string, i int, pos []int) (int, []int, bool) {
	it := &s.items[i]
	if s.p.Items[i].Label == it.Name {
		pos = append(pos, it.Match...)
	}
	return len(s.items) - i, pos, true
}

func agentTone(state string) ui.Tone {
	switch state {
	case "working", string(agentStateWaiting):
		return ui.Info
	case "needs_input":
		return ui.Warning
	case "done":
		return ui.Success
	case "errored", "limit_reached":
		return ui.Danger
	}
	return ui.Neutral
}

func (m *OS) renderKitPalette(filtered []CommandPaletteItem, grouped bool, width, visible int, hints []overlay.Hint, count, title, empty string, pal *chromekit.Palette) (string, overlay.Geometry, []overlayRowHit) {
	s := &m.kitPalette
	p := &s.p
	if p.Match == nil {
		p.Match = s.match
		p.Counter = func(b []byte, _, _ int) []byte { return append(b, s.count...) }
	}
	s.items, s.count = filtered, count
	metaW := paletteMetaWidth(filtered, grouped, width)
	s.groups = s.groups[:0]
	s.keys = s.keys[:0]
	for _, it := range filtered {
		s.keys = append(s.keys, it.Shortcut)
	}
	p.Items = p.Items[:0]
	for i, it := range filtered {
		k := kit.PaletteItem{Label: printableTitle(it.Name), Group: -1}
		if it.Shortcut != "" {
			k.Keys = s.keys[i : i+1 : i+1]
		}
		if grouped {
			if len(s.groups) == 0 || s.groups[len(s.groups)-1] != it.Category {
				s.groups = append(s.groups, it.Category)
			}
			k.Group = len(s.groups) - 1
		} else if metaW > 0 {
			k.Detail = it.Category
		}
		if glyph, _ := agentMark(it.AgentState, it.AgentSeen, it.AgentSubagents, pal); glyph != "" {
			if at := strings.Index(k.Label, glyph); at >= 0 {
				k.Tint = kit.PaletteTint{At: at, Len: len(glyph), Tone: agentTone(displayState(it.AgentState, it.AgentSeen, it.AgentSubagents))}
			}
		}
		p.Items = append(p.Items, k)
	}
	p.Groups = s.groups
	if s.hints == nil {
		s.hints = make([]kit.Hint, 0, 8)
	}
	s.hints = s.hints[:0]
	for i, h := range hints {
		s.hints = append(s.hints, kit.Hint{Key: overlay.HintKey(h.Key), Label: h.Label, Priority: len(hints) - i})
	}
	p.Hints = s.hints
	p.Title, p.Empty, p.Sigil = title, empty, []rune(chromekit.SigilMark())[0]
	before, _, _ := m.paletteList.Query.Parts()
	p.SetQuery(m.paletteList.Query.String())
	p.SetCaret(len(before))
	p.Refresh()
	if !p.IsOpen() {
		p.Open(time.Now())
	}
	p.Select(m.paletteList.Cursor)

	if rh := m.panelRoomHeight(); rh > 0 {
		visible = max(min(visible, rh-kit.PaletteHeight(0, title != "")), 1)
	}
	w, h := width+4, kit.PaletteHeight(visible, title != "")
	p.At = kcell.Rect{W: w, H: h}
	p.Width, p.Rows = w, visible
	f := m.kit.begin("palette", w, h, pal, !m.Settings.NerdFontsOff() && !m.Settings.UseASCIIOnly)
	p.Draw(f, f.Rect())
	content := m.kit.end("palette")

	geo := overlay.Geometry{Width: w, Height: h, BodyX: 2, BodyY: 1, InnerWidth: width,
		TitleBar: overlay.Rect{X0: 0, Y0: 0, X1: w, Y1: 2}}
	var rows []overlayRowHit
	for y := range h {
		if it := p.ItemAt(y); it >= 0 {
			rows = append(rows, overlayRowHit{Rect: overlay.Rect{X0: 0, Y0: y, X1: w, Y1: y + 1}, Idx: it, Focus: it == m.paletteList.Cursor})
		}
	}
	return content, geo, rows
}

func kitPaletteRowWidth(it CommandPaletteItem) int {
	w := 4 + ui.Width(printableTitle(it.Name)) + 1 + 2
	if it.Shortcut != "" {
		w += kit.KbdWidth(it.Shortcut) + 1
	}
	if cat := ui.Width(it.Category); cat > 0 {
		w += cat + 1
		if it.Shortcut != "" {
			w++
		}
	}
	return w - 2
}
