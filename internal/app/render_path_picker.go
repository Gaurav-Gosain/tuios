package app

import (
	"image"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/pathroot"

	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"github.com/charmbracelet/x/ansi"
	"tuios.dev/ui/token"
)

const (
	pathPickerMinWidth    = 30
	pathPickerMaxWidth    = 56
	pathPickerChrome      = 4
	pathPickerSearchGlyph = ""
)

func overlayRect(r image.Rectangle) overlay.Rect {
	return overlay.Rect{X0: r.Min.X, Y0: r.Min.Y, X1: r.Max.X, Y1: r.Max.Y}
}

func (m *OS) pathPickerAnchor(w *terminal.Window) (int, int) {
	border := 1
	if w.Tiled {
		border = 0
	}
	x, y := w.X+border, w.Y+border+max(w.ContentHeight()-1, 0)
	if pos, _, ok := w.GuestCursor(); ok &&
		pos.X >= 0 && pos.X < w.ContentWidth() && pos.Y >= 0 && pos.Y < w.ContentHeight() {
		x, y = w.X+border+pos.X, w.Y+border+pos.Y
	}
	if v := m.sessionView; v.on {
		x, y = v.toScreen(x, y)
		x = clampInt(x, v.clip.Min.X, max(v.clip.Max.X-1, v.clip.Min.X))
		y = clampInt(y, v.clip.Min.Y, max(v.clip.Max.Y-1, v.clip.Min.Y))
	}
	return x, y
}

const (
	pathPickerFloorWidth = 16
	pathPickerFloorRows  = 3
)

func (m *OS) pathPickerRoom(w *terminal.Window) (image.Rectangle, bool) {
	border := 1
	if w.Tiled {
		border = 0
	}
	x0, y0 := w.X+border, w.Y+border
	r := image.Rect(x0, y0, x0+w.ContentWidth(), y0+w.ContentHeight())
	if v := m.sessionView; v.on {
		ax, ay := v.toScreen(r.Min.X, r.Min.Y)
		r = r.Add(image.Pt(ax-r.Min.X, ay-r.Min.Y)).Intersect(v.clip)
	}
	r = r.Intersect(image.Rect(0, 0, m.GetRenderWidth(), m.GetRenderHeight()))
	ok := r.Dx() >= pathPickerFloorWidth+2 && r.Dy() >= pathPickerFloorRows+pathPickerChrome+1
	return r, ok
}

func (m *OS) placePathPicker(layers []*lipgloss.Layer) []*lipgloss.Layer {
	p := m.pathPicker
	if p == nil {
		return layers
	}
	p.visible = false
	if !p.loaded {
		return layers
	}
	w := m.windowByID(p.windowID)
	if w == nil {
		m.pathPicker = nil
		return layers
	}
	rw, rh := m.GetRenderWidth(), m.GetRenderHeight()
	if rw <= 0 || rh <= 0 {
		return layers
	}
	ax, ay := m.pathPickerAnchor(w)
	room, ok := m.pathPickerRoom(w)
	if !ok {
		room = image.Rect(0, 0, rw, rh)
	}

	line := p.prefix() + p.query.String()
	width := max(p.nameWidth+6, lipgloss.Width(line)+6, pathPickerMinWidth)
	width = min(width, pathPickerMaxWidth, max(room.Dx()-2, overlay.MinDialogWidth))

	rows := max(min(len(p.matches), pathPickerRows), 1)
	above, below := ay-room.Min.Y, room.Max.Y-ay-1
	if need := rows + pathPickerChrome; above < need && below < need {
		rows = max(max(above, below)-pathPickerChrome, 1)
	}

	content, geo := m.renderPathPicker(p, width, rows)
	x, y, _ := overlay.Place(overlay.PointRect(ax-3, ay), geo.Width, geo.Height, overlayRect(room), overlay.Placement{Side: overlay.SideAbove})

	p.visible = true
	p.boundsX, p.boundsY, p.boundsW, p.boundsH = x, y, geo.Width, geo.Height
	p.rowTop = y + 1
	return append(layers, lipgloss.NewLayer(content).
		X(x).Y(y).Z(config.ZIndexPathPicker).ID("path-picker"))
}

func (m *OS) renderPathPicker(p *pathPicker, width, rows int) (string, overlay.Geometry) {
	pal := m.overlayUI()
	bg := pal.Canvas

	hints := []overlay.Hint{
		{Key: "tab", Label: "open"},
		{Key: "⇧tab", Label: "up", Priority: overlay.HintOptional},
		{Key: overlay.EnterGlyph, Label: "type"},
		{Key: "esc", Label: "close"},
	}
	width = max(width, overlay.Dialog{Hints: hints}.NeedWidth())
	p.scroll = scrollWindow(p.scroll, p.cursor, len(p.matches), rows)
	p.rowIdx = p.rowIdx[:0]
	lines := make([]string, 0, rows+2)
	if len(p.matches) == 0 {
		msg := "Nothing matches"
		switch {
		case p.err != "":
			msg = p.err
		case p.loading:
			msg = "Reading the folder"
		case p.query.String() == "" && len(p.entries) == 0:
			msg = "This folder is empty"
		case p.query.String() == "":
			msg = "Only hidden files. Press alt+h to show them"
		}
		for range rows - 1 {
			lines = append(lines, overlay.Style(bg).Render(" "))
			p.rowIdx = append(p.rowIdx, -1)
		}
		ink := pal.FgDim
		if p.err != "" {
			ink = pal.Warning
		}
		lines = append(lines, overlay.Style(bg).Foreground(ink).Render("  "+overlay.Truncate(msg, width-2)))
		p.rowIdx = append(p.rowIdx, -1)
	} else {
		shown := min(rows, len(p.matches)-p.scroll)
		for range rows - shown {
			lines = append(lines, overlay.Style(bg).Render(" "))
			p.rowIdx = append(p.rowIdx, -1)
		}
		for i := p.scroll + shown - 1; i >= p.scroll; i-- {
			lines = append(lines, m.pathPickerRow(p, i, width, pal))
			p.rowIdx = append(p.rowIdx, i)
		}
	}
	rule := overlay.DashRule(width, bg, pal)
	if chromekit.CurrentLook() != (token.Look{}) {
		rule = overlay.Rule(width, bg, pal)
	}
	lines = append(lines, rule, m.pathPickerFilterLine(p, width, pal))

	dialog := overlay.Dialog{
		Title: m.pathPickerTitle(p, width-3),
		Width: width,
		Body:  strings.Join(lines, "\n"),
		Hints: hints,
	}
	return dialog.Render(pal)
}

func (m *OS) pathPickerTitle(p *pathPicker, room int) string {
	dir := printableTitle(pathroot.ContractHome(p.dir, p.home))
	if p.loading {
		dir += " " + chromekit.Ellipsis()
	}
	return truncateLeft(dir, room)
}

func truncateLeft(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if ansi.StringWidth(s) <= width {
		return s
	}
	ell := chromekit.Ellipsis()
	keep := width - ansi.StringWidth(ell)
	if keep <= 0 {
		return ell
	}
	r := []rune(s)
	for len(r) > 0 && ansi.StringWidth(string(r)) > keep {
		r = r[1:]
	}
	return ell + string(r)
}

func (m *OS) pathPickerRow(p *pathPicker, i, width int, pal chromekit.Palette) string {
	base := pal.Canvas
	e := p.entries[p.matches[i]]
	st := chromekit.RowState{Cursor: i == p.cursor, Focused: true, Hover: i == p.hover}
	ground := pal.Ground(st, base)

	lk := menuLook()
	marker := "  "
	if st.Cursor {
		marker = chromekit.Sigil()
		if lk.Select == token.SelectBar {
			marker = string(barGlyph(&m.Settings)) + " "
		}
	}
	out := overlay.Style(ground).Foreground(pal.Accent).Bold(true).Render(marker)

	s := &m.Settings
	if fileIconsOn(s) {
		mark := fileRowMark(e.Icon, e.Dir, false, s)
		ink := pal.FgDim
		if e.Dir {
			ink = pal.AccentBright
		}
		if mark.Hex != "" {
			ink = theme.FileIconInkOn(mark.Hex, ground)
		}
		out += overlay.Style(ground).Foreground(ink).Render(mark.Glyph) + overlay.Style(ground).Render(" ")
	}

	ink := pal.Fg
	if !st.Cursor && !st.Hover {
		ink = pal.FgDim
		if e.Dir {
			ink = pal.Fg
		}
	}
	if st.Cursor && lk.Select == token.SelectText {
		ink = pal.Accent
	}
	name := printableTitle(e.Name)
	room := max(width-lipgloss.Width(out)-boolInt(e.Dir), 1)
	out += overlay.Style(ground).Foreground(ink).Bold(st.Cursor).Render(overlay.Truncate(name, room))
	if e.Dir {
		out += overlay.Style(ground).Foreground(pal.FgMute).Render("/")
	}
	return pillRow(pal.Row(out, width, st, base), lk.Select == token.SelectPill && st.Cursor, ground, base)
}

func (m *OS) pathPickerFilterLine(p *pathPicker, width int, pal chromekit.Palette) string {
	base := pal.Canvas
	glyph := strings.TrimSuffix(chromekit.FieldSigil(), " ")
	if !m.Settings.NerdFontsOff() && !chromekit.UseASCII() {
		glyph = pathPickerSearchGlyph
	}
	lead := overlay.Style(base).Foreground(pal.AccentBright).Render(glyph) + overlay.Style(base).Render(" ")
	room := max(width-lipgloss.Width(lead)-1, 1)
	prefix := printableTitle(p.prefix())
	before, at, after := p.query.Parts()
	before, at, after = printableTitle(before), printableTitle(at), printableTitle(after)
	if left := room - ansi.StringWidth(before+at+after) - 1; ansi.StringWidth(prefix) > left {
		prefix = ""
		if left > 0 {
			prefix = truncateLeft(printableTitle(p.prefix()), left)
		}
	}
	return lead +
		overlay.Style(base).Foreground(pal.Accent).Bold(true).Render(prefix) +
		overlay.FieldLine(before, at, after, max(room-ansi.StringWidth(prefix), 1), base, pal.Fg)
}
