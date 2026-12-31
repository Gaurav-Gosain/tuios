package app

import (
	"slices"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
)

const filesLookHeader = 1

func (m *OS) quickLookFilesSync() tea.Cmd {
	ql := &m.quickLook
	if !m.explorer.open || !m.explorer.look {
		m.dropQuickLook()
		return nil
	}
	t, ok := m.filesLookTarget()
	if !ok || m.FilesViewPrompt() && m.GetRenderWidth() < filesLookSplitW {
		if ql.open {
			m.dropQuickLook()
		}
		return nil
	}
	ql.open, ql.files = true, true
	if m.FilesViewPrompt() {
		ql.full = false
	}
	if ql.walked {
		if t == ql.walkFrom {
			return nil
		}
		ql.walked, ql.rejoin, ql.inside, ql.dirWant = false, false, false, ""
	}
	if t == ql.target {
		return nil
	}
	return m.quickLookShow(t)
}

func (m *OS) quickLookCovered() bool {
	z := m.quickLookZ()
	covered := false
	m.eachOverlayGate(func(kind string, open bool) bool {
		covered = open && m.overlayZ(kind) >= z
		return !covered
	})
	return covered
}

func (m *OS) quickLookZ() int {
	switch {
	case m.quickLook.free:
		return config.ZIndexOverlayBase + len(m.OverlayZOrder)
	case m.quickLook.files:
		return m.overlayZ(overlayKindFiles) + 1
	}
	return config.ZIndexLogs
}

func (m *OS) filesLookHeader(pal *chromekit.Palette, w int) string {
	ql := &m.quickLook
	c := (*ckCanvas)(nil).reset(w, 1, ckColor(pal.Panel))
	t := ql.target
	icon := fileIconFor(t.name, t.dir)
	name := t.name
	if ql.files && m.GetRenderWidth() < filesLookSplitW && m.filesOther() != nil && t.path != "" {
		name = printableRunes(m.filesCur().short(t.path))
	}
	if t.dir {
		name += "/"
	}
	x := 1
	if icon.Glyph != "" && !m.Settings.NoNerdFont && !chromekit.UseASCII() {
		x = c.text(x, 0, w-1, ckSeg{t: icon.Glyph + " ", fg: pal.AccentBright})
	}
	seg := func(segs []ckSeg, key, label string) []ckSeg {
		if len(segs) > 0 {
			segs = append(segs, ckSeg{t: "   "})
		}
		return append(segs, ckSeg{t: key, fg: pal.AccentBright, attrs: ckBold}, ckSeg{t: " " + label, fg: pal.FgDim})
	}
	hint := func(segs []ckSeg, table config.Table, action, label string) []ckSeg {
		if m.KeybindRegistry == nil {
			return segs
		}
		keys := m.KeybindRegistry.Keys(table, action)
		if len(keys) == 0 {
			return segs
		}
		return seg(segs, keys[0], label)
	}
	if ql.zoom.Scale > 0 {
		var zoom []ckSeg
		if m.KeybindRegistry != nil {
			for _, h := range m.quickLookZoomHints(nil, config.TableQuickLookInside) {
				zoom = seg(zoom, h.Key, h.Label)
			}
		}
		if len(zoom) == 0 || x+ckWidth(zoom...)+8 > w {
			zoom = []ckSeg{{t: zoomLabel(ql.zoom.Scale), fg: pal.AccentBright}}
		}
		if ckWidth(zoom...)+x+3 < w {
			right := c.textR(w-1, 0, zoom...)
			c.text(x, 0, right-2, ckSeg{t: filesDisplayName(name, right-x-2), fg: pal.Fg, attrs: ckBold})
			return c.render()
		}
	}
	c.text(x, 0, w-1, ckSeg{t: filesDisplayName(name, w-1-x), fg: pal.Fg, attrs: ckBold})
	var lead, full []ckSeg
	switch q := ql.copy; {
	case q != nil && !q.cm.Implicit && q.cm.State.InVisual():
		lead = seg(seg(nil, "y", "copy"), "esc", "end the selection")
	case q != nil && !q.cm.Implicit:
		lead = seg(seg(nil, "v", "select"), "q", "leave copy mode")
	case ql.inside:
		lead = hint(lead, config.TableQuickLookInside, "go_back", "back to the list")
	default:
		lead = hint(lead, config.TableQuickLook, "go_inside", "read inside")
	}
	full = lead
	if ql.cursorShown() {
		full = hint(slices.Clone(lead), config.TableQuickLookInside, "select_text", "select")
		full = hint(full, config.TableQuickLookInside, config.ActionCopyMode, "copy mode")
	}
	lead = hint(lead, config.TableFiles, config.ActionFilesFill, "fill")
	full = hint(full, config.TableFiles, config.ActionFilesFill, "fill")
	for _, segs := range [...][]ckSeg{full, lead} {
		if ckWidth(segs...)+ckWidth(ckSeg{t: name})+6 < w {
			c.textR(w-1, 0, segs...)
			break
		}
	}
	return c.render()
}
