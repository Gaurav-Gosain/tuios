package app

import (
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

type dockSessionCell struct {
	Text   string
	Width  int
	Action DockSessionAction
}

func (m *OS) buildDockSessionStrip() (string, []dockSessionCell) {
	m.ensureDockPlan()
	if !m.dockPlan.Has(config.DockComponentSessionControls) {
		return "", nil
	}
	if !dockSessionControlsFit(m.GetRenderWidth()) {
		return "", nil
	}

	pal := m.surfaceUIPtr(surfaceDock)
	cells := make([]dockSessionCell, 0, 4)
	if present, waiting := m.dockAgents(); present {
		cells = append(cells, m.dockAgentsCell(waiting, pal))
	}
	if m.CanCreateSession() {
		cells = append(cells, m.dockSessionCell(DockSessionNew, pal))
	}
	if m.CanLeaveRunning() {
		cells = append(cells, m.dockSessionCell(DockSessionLeave, pal))
	}
	cells = append(cells, m.dockSessionCell(DockSessionClose, pal))

	var b strings.Builder
	b.WriteString(" ")
	for _, c := range cells {
		b.WriteString(c.Text)
	}
	b.WriteString(" ")
	return b.String(), cells
}

func (m *OS) dockSessionStripWidth() int {
	strip, _ := m.buildDockSessionStrip()
	return lipgloss.Width(strip)
}

func (m *OS) dockAgentsCell(waiting int, pal *chromekit.Palette) dockSessionCell {
	body := " " + dockSessionIcon(DockSessionAgents, &m.Settings) + " "
	st := sgrStyle{bold: true}
	switch {
	case waiting > 0:
		body += strconv.Itoa(min(waiting, 99)) + " "
		st.fg = theme.Readable(pal.Attention, pal.Canvas)
	case m.dockSessionHover == DockSessionAgents:
		st.fg = theme.Readable(pal.AccentBright, pal.Canvas)
	default:
		st.fg = pal.Fg
	}
	return dockSessionCell{Text: sgrRun(st, body, "", 0, ""), Width: lipgloss.Width(body), Action: DockSessionAgents}
}

func (m *OS) dockSessionCell(a DockSessionAction, pal *chromekit.Palette) dockSessionCell {
	body := " " + dockSessionIcon(a, &m.Settings) + " "

	var st sgrStyle
	hovered := m.dockSessionHover == a
	switch {
	case a != DockSessionClose && hovered:
		st = sgrStyle{fg: theme.Readable(pal.AccentBright, pal.Canvas), bold: true}
	case a != DockSessionClose:
		st = sgrStyle{fg: pal.Fg, bold: true}
	case hovered:
		st = sgrStyle{fg: theme.Readable(pal.Warn, pal.Canvas), bold: true}
	default:
		st = sgrStyle{fg: theme.Readable(pal.FgMute, pal.Canvas)}
	}

	return dockSessionCell{Text: sgrRun(st, body, "", 0, ""), Width: lipgloss.Width(body), Action: a}
}
