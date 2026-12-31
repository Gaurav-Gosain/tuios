package app

import (
	"image/color"
	"path/filepath"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/diffview"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
)

const (
	locatePickerWidth = 100
	locateContext     = 3
	locateMinRows     = 4
)

func (m *OS) locateOverlay() *listOverlay {
	l := &m.locate
	rows := m.locateFiltered()
	cfg := &listOverlay{
		Kind:       overlayKindLocate,
		Title:      m.locateTitle(),
		Width:      locatePickerWidth,
		MaxVisible: min(max(len(rows), locateMinRows), listOverlayRows),
		Search:     true,
		QueryParts: l.list.Query.Parts,
		Count:      len(rows),
		Selected:   l.list.Cursor,
		Scroll:     &l.list.Scroll,
		Pending:    l.running && len(l.rows) == 0,
		Hints: []overlay.Hint{
			{Key: overlay.EnterGlyph, Label: "open"},
			{Key: "esc", Label: "close"},
		},
		RenderRow: func(i int, selected bool, bg color.Color, pal *chromekit.Palette, width int) string {
			return m.locateRow(l.rows[rows[i]], selected, bg, pal, width)
		},
	}
	switch {
	case l.asking:
		cfg.MaxVisible = 1
		cfg.EmptyMsg = "Type a command that prints file:line locations"
		cfg.EmptyHint = overlay.Hint{Key: overlay.EnterGlyph, Label: "run"}
		cfg.Hints = []overlay.Hint{{Key: overlay.EnterGlyph, Label: "run"}, {Key: "esc", Label: "close"}}
	case len(l.rows) == 0:
		cfg.EmptyMsg = "The command printed no locations"
	case len(rows) == 0:
		cfg.EmptyMsg = "No location matches '" + strings.TrimSpace(l.list.Query.String()) + "'"
	}
	if !l.asking && l.source == "" {
		cfg.Hints = []overlay.Hint{
			{Key: overlay.EnterGlyph, Label: "open"},
			{Key: "ctrl+r", Label: "run again"},
			{Key: "esc", Label: "close"},
		}
	}
	if !l.asking && len(rows) > 0 {
		cfg.DetailStyled = true
		cfg.DetailFor = m.locatePreviewLines
	}
	return cfg
}

func (m *OS) locateTitle() string {
	l := &m.locate
	if l.asking {
		return "Find locations from a command"
	}
	title := "Locations: " + printableTitle(l.title)
	switch {
	case l.running:
		title += "  (running)"
	case l.full:
		title += "  (first " + strconv.Itoa(len(l.rows)) + ")"
	case l.exit != "":
		title += "  (" + l.exit + ", " + plural.Count(len(l.rows), "location") + ")"
	default:
		title += "  (" + plural.Count(len(l.rows), "location") + ")"
	}
	return title
}

func (m *OS) renderLocate() (string, overlay.Geometry, []overlayRowHit) {
	cfg := m.locateOverlay()
	_, visible, _ := m.listOverlayLayout(cfg)
	m.locate.list.Fit(cfg.Count, visible)
	cfg.Selected = m.locate.list.Cursor
	return m.renderListOverlay(cfg)
}

func (m *OS) locateRow(r locateRow, selected bool, bg color.Color, pal *chromekit.Palette, width int) string {
	marker := listRowMarker(selected)
	room := width - lipgloss.Width(marker)
	labelFg := pal.FgDim
	if selected {
		labelFg = pal.Fg
	}
	label := printableTitle(r.label)
	if lw := lipgloss.Width(label); lw > room*3/5 {
		label = shortenMiddle(label, max(room*3/5, 8))
	}
	out := overlay.BoldText(bg, pal.Accent, true, marker) +
		overlay.BoldText(bg, labelFg, selected, label)
	used := lipgloss.Width(marker) + lipgloss.Width(label)
	if text := printableTitle(r.text); text != "" && width-used-2 > 4 {
		out += overlay.PlainText(bg, "  ") +
			overlay.Text(bg, pal.FgMute, overlay.Truncate(text, width-used-2))
	}
	if gap := width - lipgloss.Width(out); gap > 0 {
		out += overlay.PlainText(bg, strings.Repeat(" ", gap))
	}
	return out
}

func (m *OS) locatePreviewLines(width int) []string {
	row, ok := m.locateCurrent()
	if !ok {
		return nil
	}
	pal := m.overlayUI()
	p := m.locate.preview
	if p.cut && row.hit.Line >= len(p.lines) {
		p.problem = "This line is beyond the preview limit. Press Enter to open the file."
	} else if len(p.lines) > 0 && row.hit.Line > len(p.lines) {
		p.problem = "The file has fewer lines. Check the location."
	}
	head := overlay.Text(pal.Surface, pal.FgMute, overlay.Truncate(printableTitle(m.locateShownPath(p.path)), width))
	height := 2*locateContext + 1
	out := make([]string, 0, height+1)
	out = append(out, head)
	if p.key == "" || p.key == "loading" || p.problem != "" || len(p.lines) == 0 {
		msg := p.problem
		if msg == "" {
			msg = " "
		}
		out = append(out, overlay.Text(pal.Surface, pal.FgMute, overlay.Truncate(msg, width)))
		for len(out) < height+1 {
			out = append(out, "")
		}
		return out
	}
	hit := row.hit.Line
	from := max(hit-locateContext, 1)
	to := min(from+height-1, len(p.lines))
	from = max(to-height+1, 1)
	text := make([]string, 0, height)
	for n := from; n <= to; n++ {
		text = append(text, locatePrintable(p.lines[n-1]))
	}
	spans := diffview.Highlight(p.path, text)
	dv := diffTheme(pal, pal.Surface)
	numW := len(strconv.Itoa(to)) + 1
	mark := overlay.BoldText(pal.Surface, pal.Accent, true, "› ")
	blank := overlay.PlainText(pal.Surface, "  ")
	for i, t := range text {
		n := from + i
		cursor := n == hit
		var sp []diffview.Span
		if i < len(spans) {
			sp = spans[i]
		}
		lead := blank
		if cursor {
			lead = mark
		}
		out = append(out, lead+dv.Gutter(n, numW, diffview.Context, cursor)+dv.Code(t, sp, diffview.Range{}, diffview.Context, cursor, 0, width-numW-2))
	}
	for len(out) < height+1 {
		out = append(out, "")
	}
	return out
}

func locatePrintable(s string) string {
	if len(s) > 512 {
		s = s[:512]
	}
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) {
			return ' '
		}
		return r
	}, s)
}

func (m *OS) locateShownPath(p string) string {
	if rel, err := filepath.Rel(m.locate.cwd, p); err == nil && !strings.HasPrefix(rel, "..") {
		return rel
	}
	return p
}
