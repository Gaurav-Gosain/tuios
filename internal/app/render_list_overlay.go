package app

import (
	"fmt"
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	kcell "tuios.dev/cell"
	"tuios.dev/cellstr"
	"tuios.dev/ui"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/token"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/kitlook"
	"github.com/Gaurav-Gosain/tuios/internal/kitpanel"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

type listOverlay struct {
	Kind         string
	Title        string
	Width        int
	MaxVisible   int
	Search       bool
	Query        string
	QueryParts   func() (before, at, after string)
	Count        int
	Selected     int
	Scroll       *int
	EmptyMsg     string
	EmptyHint    overlay.Hint
	Pending      bool
	Hints        []overlay.Hint
	DetailFor    func(width int) []string
	DetailAt     func(x, y int)
	DetailStyled bool
	RenderRow    func(i int, selected bool, rowBg color.Color, pal *chromekit.Palette, width int) string
	Position     func() (n, of int)
	Unfocused    bool
	Marked       bool
	Tabs         []string
	Tab          int
	Subtitle     string
	Status       string
	HidePosition bool
	Placeholder  string
}

func (m *OS) listOverlayLayout(cfg *listOverlay) (width, rows int, hints []overlay.Hint) {
	width = m.panelWidth(cfg.Width)
	hints = m.listHints(cfg.Hints)
	extra := 0
	if cfg.Subtitle != "" {
		extra = kitSubtitleRows
	}
	if cfg.DetailFor != nil {
		if n := len(cfg.DetailFor(max(width-2, 1))); n > 0 {
			extra += n + 1
		}
	}
	rows, hints = m.kitPanelRows(cfg.MaxVisible, extra, cfg.Title != "", cfg.Search, len(cfg.Tabs) > 0, hints)
	return width, rows, hints
}

func (m *OS) kitPanelRows(preferred, extra int, title, field, tabs bool, hints []overlay.Hint) (int, []overlay.Hint) {
	rh := m.panelRoomHeight()
	if rh <= 0 {
		return preferred, hints
	}
	boxed := kitpanel.Boxed(m.overlayUI())
	chrome := kitpanel.Chrome(title, field, tabs, len(hints) > 0, boxed) + extra
	if len(hints) > 0 && min(preferred, listOverlayMinRows)+chrome > rh {
		hints = nil
		chrome = kitpanel.Chrome(title, field, tabs, false, boxed) + extra
	}
	return max(min(preferred, rh-chrome), 1), hints
}

func (m *OS) kitLinesPanel(kind, title string, width int, lines []string, hints []overlay.Hint, note string) (string, overlay.Geometry) {
	pal := m.overlayUI()
	p := kitpanel.Panel{Title: title, Width: width, Body: len(lines), Hints: m.listHints(hints), Note: note, Boxed: kitpanel.Boxed(pal)}
	return m.drawKitPanel(kind, p, pal, func(f *ui.Frame, r kcell.Rect) {
		base := f.Style(kpSurface, 0)
		for i, l := range lines {
			kitpanel.Text(f, r.X, r.Y+i, r.W, l, base)
		}
	})
}

func (m *OS) renderListOverlay(cfg *listOverlay) (string, overlay.Geometry, []overlayRowHit) {
	pal := m.overlayUI()
	cfg.Width, cfg.MaxVisible, cfg.Hints = m.listOverlayLayout(cfg)
	scroll := 0
	if cfg.Scroll != nil {
		*cfg.Scroll = scrollWindow(*cfg.Scroll, cfg.Selected, cfg.Count, cfg.MaxVisible)
		scroll = *cfg.Scroll
	}
	var detail []string
	if cfg.DetailFor != nil {
		detail = cfg.DetailFor(max(cfg.Width-2, 1))
	}
	lead := 0
	if cfg.Subtitle != "" {
		lead = kitSubtitleRows
	}
	p := kitpanel.Panel{Title: cfg.Title, Width: cfg.Width, Body: lead + cfg.MaxVisible, Hints: cfg.Hints, Boxed: kitpanel.Boxed(pal), Tabs: cfg.Tabs, Tab: cfg.Tab}
	if len(detail) > 0 {
		p.Body += 1 + len(detail)
	}
	pos := ""
	if cfg.Count > cfg.MaxVisible && !cfg.HidePosition {
		n, of := cfg.Selected+1, cfg.Count
		if cfg.Position != nil {
			n, of = cfg.Position()
		}
		pos = fmt.Sprintf("%d of %d", n, of)
	}
	if cfg.Search {
		fd := &kitpanel.Field{Before: cfg.Query, Count: pos, Hint: cfg.Placeholder}
		if cfg.Status != "" {
			fd.Count = cfg.Status
		}
		if cfg.QueryParts != nil {
			fd.Before, fd.At, fd.After = cfg.QueryParts()
		}
		p.Field = fd
	} else {
		p.Note = pos
	}
	if _, h := p.Size(); len(detail) > 0 && m.panelRoomHeight() > 0 && h > m.panelRoomHeight() {
		detail, p.Body = nil, lead+cfg.MaxVisible
	}
	start, end := scroll, min(scroll+cfg.MaxVisible, cfg.Count)
	content, geo := m.drawKitPanel(cfg.Kind, p, pal, func(f *ui.Frame, r kcell.Rect) {
		if cfg.Subtitle != "" {
			f.TextCut(r.X, r.Y, cfg.Subtitle, f.Style(kpMuted, 0), r.W)
			r.Y += lead
		}
		if cfg.Count == 0 && !cfg.Pending {
			msg, hint := cfg.EmptyMsg, cfg.EmptyHint
			if msg == "" {
				msg = "Nothing here"
			}
			if hint.Key == "" {
				hint = overlay.Hint{Key: "esc", Label: "close"}
			}
			kit.Empty{Title: msg, Hint: kit.Hint{Key: overlay.HintKey(hint.Key), Label: hint.Label}}.Draw(f, kcell.Rect{X: r.X, Y: r.Y, W: r.W, H: cfg.MaxVisible})
		}
		for i := start; i < end; i++ {
			var st token.State
			if i == cfg.Selected {
				st = token.Selected
				if !cfg.Unfocused {
					st |= token.Focused
				}
			}
			y := r.Y + i - start
			if f.Flat() {
				rs := chromekit.RowState{Cursor: i == cfg.Selected, Focused: !cfg.Unfocused}
				ground := pal.Ground(rs, pal.Surface)
				line := cfg.RenderRow(i, rs.Cursor, ground, pal, cfg.Width)
				if cfg.Marked {
					line = chromekit.Fill(line, cfg.Width, ground)
				} else {
					line = pal.Row(line, cfg.Width, rs, pal.Surface)
				}
				kitpanel.Text(f, r.X, y, r.W, line, f.Style(kpSurface, 0))
				continue
			}
			ground := kitRow(f, kcell.Rect{X: r.X, Y: y, W: r.W, H: 1}, st)
			line := cfg.RenderRow(i, i == cfg.Selected, kitlook.Color(ground.Bg), pal, r.W-2)
			kitpanel.Text(f, r.X+1, y, r.W-2, line, f.Style(kpRow, st))
			kitLegible(f, r.X+1, y, r.W-2)
		}
		y := r.Y + cfg.MaxVisible + 1
		for _, l := range detail {
			if cfg.DetailStyled {
				kitpanel.Text(f, r.X+1, y, r.W-2, l, f.Style(kpSurface, 0))
			} else {
				f.TextCut(r.X+1, y, l, f.Style(ui.TextInk, 0), r.W-2)
			}
			y++
		}
	})
	if cfg.DetailAt != nil && len(detail) > 0 {
		cfg.DetailAt(geo.BodyX+1, geo.BodyY+lead+cfg.MaxVisible+1)
	}
	rows := make([]overlayRowHit, 0, max(end-start, 0))
	for i := start; i < end; i++ {
		rowY := geo.BodyY + lead + i - start
		rows = append(rows, overlayRowHit{
			Rect:  overlay.Rect{X0: 0, Y0: rowY, X1: geo.Width, Y1: rowY + 1},
			Idx:   i,
			Focus: i == cfg.Selected && !cfg.Unfocused,
		})
	}
	return content, geo, rows
}

func (m *OS) simpleOverlayPanel(kind, title string, bodyLines []string, hints []overlay.Hint) (string, overlay.Geometry, []overlayRowHit) {
	width := m.panelWidth(simplePanelWidth)
	var lines []string
	for _, l := range bodyLines {
		lines = append(lines, wrapPlain(l, width-2)...)
	}
	pal := m.overlayUI()
	p := kitpanel.Panel{Title: title, Width: width, Body: len(lines), Hints: hints, Boxed: kitpanel.Boxed(pal)}
	content, geo := m.drawKitPanel(kind, p, pal, func(f *ui.Frame, r kcell.Rect) {
		for i, l := range lines {
			f.TextCut(r.X, r.Y+i, l, f.Style(kpMuted, 0), r.W)
		}
	})
	return content, geo, nil
}

const simplePanelWidth = 52

func wrapPlain(s string, width int) []string {
	width = max(width, 1)
	if s == "" || (len(s) <= width && cellstr.Width(s) <= width) {
		return []string{s}
	}
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return nil
	}
	return cellstr.Wrap(s, width, cellstr.WrapOptions{})
}

const listOverlayRows = 10

const (
	kitSubtitleRows = 3
	kitColumnGap    = 2

	listOverlayMinRows = 3
)

func listRowMarker(selected bool) string {
	if selected {
		return chromekit.Sigil()
	}
	return "  "
}

func listRowSpans(width int, marker, left, right string, bg color.Color, pal *chromekit.Palette) string {
	m := overlay.BoldText(bg, pal.Accent, true, marker)
	ell := overlay.Text(bg, pal.FgMute, chromekit.Ellipsis())
	avail := width - lipgloss.Width(m) - lipgloss.Width(right) - kitColumnGap
	if lipgloss.Width(left) > avail {
		left = ansi.Truncate(left, max(avail-lipgloss.Width(ell), 0), "") + ell
	}
	gap := max(width-lipgloss.Width(m)-lipgloss.Width(left)-lipgloss.Width(right), kitColumnGap)
	return m + left + overlay.PlainText(bg, strings.Repeat(" ", gap)) + right
}

func listRowLine(width int, marker, label, trailing string, labelColor, trailingColor color.Color, bold bool, bg color.Color, pal *chromekit.Palette) string {
	left := overlay.BoldText(bg, pal.Accent, true, marker) +
		overlay.BoldText(bg, labelColor, bold, label)
	trail := ""
	if trailing != "" {
		trail = overlay.Text(bg, trailingColor, trailing)
	}
	gap := max(width-lipgloss.Width(left)-lipgloss.Width(trail), kitColumnGap)
	return left + overlay.PlainText(bg, strings.Repeat(" ", gap)) + trail
}

func listRowHints(count int, query string, actions ...overlay.Hint) []overlay.Hint {
	if count == 0 {
		actions = nil
		if query != "" {
			actions = []overlay.Hint{{Key: "ctrl+u", Label: "clear the search"}}
		}
	}
	return append(actions, overlay.Hint{Key: "esc", Label: "close"})
}
