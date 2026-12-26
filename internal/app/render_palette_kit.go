package app

import (
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	kcell "tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/kit"
)

type kitPaletteState struct {
	p     kit.Palette
	rows  []kit.PaletteRow
	keys  []string
	count string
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

func (m *OS) renderKitPalette(filtered []CommandPaletteItem, metaW, width, visible int, hints []overlay.Hint, count, title, empty string, pal *chromekit.Palette) (string, overlay.Geometry, []overlayRowHit) {
	s := &m.kitPalette
	p := &s.p
	if p.Counter == nil {
		p.Counter = func(b []byte, _, _ int) []byte { return append(b, s.count...) }
	}
	s.count = count
	s.keys = slices.Grow(s.keys[:0], len(filtered))
	p.Items = p.Items[:0]
	for ri, row := range s.rows {
		i := row.Item
		if i < 0 {
			continue
		}
		it := &filtered[i]
		s.keys = append(s.keys, it.Shortcut)
		k := kit.PaletteItem{Label: printableTitle(it.Name)}
		if k.Label != it.Name {
			s.rows[ri].Match = nil
		}
		if it.Shortcut != "" {
			k.Keys = s.keys[i : i+1 : i+1]
		}
		if metaW > 0 {
			k.Detail = it.Category
		}
		if glyph, _ := agentMark(it.AgentState, it.AgentSeen, it.AgentSubagents, pal); glyph != "" {
			if at := strings.Index(k.Label, glyph); at >= 0 {
				k.Tint = kit.PaletteTint{At: at, Len: len(glyph), Tone: agentTone(displayState(it.AgentState, it.AgentSeen, it.AgentSubagents))}
			}
		}
		p.Items = append(p.Items, k)
	}
	p.Hints = p.Hints[:0]
	for i, h := range hints {
		p.Hints = append(p.Hints, kit.Hint{Key: overlay.HintKey(h.Key), Label: h.Label, Priority: len(hints) - i})
	}
	p.Title, p.Empty, p.Sigil = title, empty, []rune(chromekit.SigilMark())[0]
	before, _, _ := m.paletteList.Query.Parts()
	p.SetQuery(m.paletteList.Query.String())
	p.SetCaret(len(before))
	p.SetRows(s.rows)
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
			rows = append(rows, m.paletteHit(it, y, w))
		}
	}
	return content, geo, rows
}

func (m *OS) paletteHit(item, y, w int) overlayRowHit {
	return overlayRowHit{Rect: overlay.Rect{Y0: y, X1: w, Y1: y + 1}, Idx: item, Focus: item == m.paletteList.Cursor}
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
