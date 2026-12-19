package app

import (
	"image/color"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"github.com/Gaurav-Gosain/tuios/pkg/applist"
)

const (
	launcherInnerWidth = 72
	launcherMaxVisible = 12

	launcherDetailWidth = 46
)

var launcherHints = []overlay.Hint{
	{Key: hintListMove, Label: "move"},
	{Key: overlay.EnterGlyph, Label: "run"},
	{Key: "space", Label: "arguments"},
	{Key: "⇥", Label: "type it out"},
	{Key: "esc", Label: "close"},
}

func (m *OS) launcherOverlay() listOverlay {
	return listOverlay{
		Kind:       "launcher",
		Title:      "Run a program",
		Width:      launcherInnerWidth,
		MaxVisible: launcherMaxVisible,
		Search:     true,
		QueryParts: launcherPicker().parts(m),
		Hints:      launcherHints,
	}
}

func (m *OS) launcherLayout() (width, rows int, hints []overlay.Hint) {
	return m.listOverlayLayout(m.launcherOverlay())
}

func (m *OS) launcherIconWidth() int {
	if !m.launcherGraphicsReady() {
		return 0
	}
	return launcherIconCols
}

func (m *OS) renderLauncher() (string, overlay.Geometry, []overlayRowHit) {
	items := m.launcherItems()
	filter, _ := m.launcherQuery()
	filtered := FilterLauncherItems(items, filter, m.launchHistory)
	_, visible, _ := m.launcherLayout()
	iconW := m.launcherIconWidth()
	m.launcherList.Fit(len(filtered), visible)

	cfg := m.launcherOverlay()
	cfg.Count = len(filtered)
	cfg.Selected = m.launcherList.Cursor
	cfg.Scroll = &m.launcherList.Scroll
	cfg.EmptyMsg = m.launcherEmptyLine()
	cfg.Pending = cfg.EmptyMsg == ""
	cfg.RenderRow = func(i int, selected bool, rowBg color.Color, pal chromekit.Palette, width int) string {
		return launcherRow(filtered[i], selected, rowBg, pal, width, iconW)
	}
	content, geo, rows := m.renderListOverlay(cfg)

	m.launcherIconCells = m.launcherIconCells[:0]
	if iconW > 0 {
		x := geo.BodyX + 3
		if theme.Depth() == chromekit.Depth16 {
			x = geo.BodyX + 2
		}
		for _, r := range rows {
			m.launcherIconCells = append(m.launcherIconCells, launcherIconPlacement{
				Name: filtered[r.Idx].Entry.Icon,
				X:    x,
				Y:    r.Rect.Y0,
			})
		}
	}
	return content, geo, rows
}

// LauncherVisibleIcons is the icon name of every row currently drawn, for the
// command that decodes them. Only the drawn rows: a list of several thousand
// programs would otherwise decode hundreds of pictures nobody is looking at.
func (m *OS) LauncherVisibleIcons() []string {
	if !m.launcherGraphicsReady() {
		return nil
	}
	filtered := m.filteredLauncherItems()
	_, visible, _ := m.launcherLayout()
	start := scrollWindow(m.launcherList.Scroll, m.launcherList.Cursor, len(filtered), visible)
	end := min(start+visible, len(filtered))
	out := make([]string, 0, max(end-start, 0))
	for i := start; i < end; i++ {
		if icon := filtered[i].Entry.Icon; icon != "" {
			out = append(out, icon)
		}
	}
	return out
}

func (m *OS) launcherEmptyLine() string {
	if len(m.LauncherItems) == 0 {
		if m.launcherScanned {
			return "No programs found on PATH."
		}
		if !overlay.ShowLoading(m.LauncherOpenedAt, time.Now()) {
			return ""
		}
		return "Scanning for programs" + chromekit.Ellipsis()
	}
	return "No program matches"
}

func launcherRow(item LauncherItem, selected bool, bg color.Color, pal chromekit.Palette, width, iconW int) string {
	nameColor := pal.FgDim
	if selected {
		nameColor = pal.Fg
	}

	detail := ""
	detailW := 0
	if width >= launcherDetailWidth {
		if d := launcherDetail(item.Entry); d != "" {
			d = overlay.Truncate(d, width/3)
			detail = overlay.Style(bg).Foreground(pal.FgDim).Render(d)
			detailW = lipgloss.Width(d)
		}
	}

	marker := "  "
	if selected {
		marker = "› "
	}
	icon := overlay.Style(bg).Render(strings.Repeat(" ", iconW))

	name := overlay.Truncate(item.Entry.Label(), max(width-2-iconW-detailW-kitColumnGap, 1))
	left := overlay.Style(bg).Foreground(theme.Readable(pal.Accent, bg)).Bold(true).Render(marker) +
		icon + launcherRowName(name, item.Match, bg, nameColor, selected, pal)

	gap := max(width-lipgloss.Width(left)-detailW, kitColumnGap)
	return left + overlay.Style(bg).Render(strings.Repeat(" ", gap)) + detail
}

func launcherDetail(e applist.Entry) string {
	if e.Detail != "" {
		return e.Detail
	}
	return e.Dir
}

func launcherRowName(name string, match []int, bg, nameColor color.Color, selected bool, pal chromekit.Palette) string {
	return paletteRowName(name, "", false, 0, match, bg, nameColor, selected, pal)
}
