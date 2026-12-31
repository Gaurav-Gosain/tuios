package app

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

type keepAwakeState struct {
	known  bool
	p      session.KeepAwakePayload
	asked  bool
	warned bool
	anim   awakeAnim
}

// KeepAwakeMsg is the daemon's keep-awake state, pushed on attach and on
// each change.
type KeepAwakeMsg struct{ Payload session.KeepAwakePayload }

type keepAwakeSetMsg struct {
	mode    string
	err     error
	saveErr string
	holdErr string
}

const (
	awakeGlyphOn    = "\U000F0176"
	awakeGlyphOff   = "\U000F06CA"
	awakeGlyphASCII = "c[_]"
)

// KeepAwakeKnown reports whether the daemon told this client its keep-awake
// state.
func (m *OS) KeepAwakeKnown() bool { return m.keepAwake.known }

// KeepAwakeMode is the daemon's keep-awake mode, or "" before it said.
func (m *OS) KeepAwakeMode() string {
	if !m.keepAwake.known {
		return ""
	}
	return m.keepAwake.p.Mode
}

func (m *OS) handleKeepAwake(p session.KeepAwakePayload) {
	st := &m.keepAwake
	was := st.p
	known := st.known
	st.known, st.p = true, p
	if p.Mode == config.KeepAwakeOff || p.Power != "battery" {
		st.warned = false
	}
	if p.Mode != config.KeepAwakeOff && p.OS == "darwin" && p.Power == "battery" && !st.warned &&
		(st.asked || (known && was.Power == "ac")) {
		st.warned = true
		m.ShowNotification("This Mac runs on battery. It sleeps when you close the lid. Connect the power adapter to keep it awake with the lid closed.",
			"warning", 3*m.Settings.NotificationDuration)
	}
	if p.Error != "" && (st.asked || was.Error != p.Error) {
		m.ShowNotification("Keep awake cannot hold the computer awake: "+p.Error, "error", 2*m.Settings.NotificationDuration)
	}
	st.asked = false
	m.MarkAllDirty()
}

// ToggleKeepAwake turns keep awake on, while a pane is busy, or off. The
// dock cup, the command palette and toggle_keep_awake call it.
func (m *OS) ToggleKeepAwake() tea.Cmd {
	if !m.keepAwake.known {
		m.ShowNotification("Keep awake needs a tuios daemon on this computer.", "warning", m.Settings.NotificationDuration)
		return nil
	}
	mode := config.KeepAwakeBusy
	if m.keepAwake.p.Mode != config.KeepAwakeOff {
		mode = config.KeepAwakeOff
	}
	return m.SetKeepAwake(mode)
}

// SetKeepAwake asks the daemon for a keep-awake mode. Turning it on plays the
// coffee animation, unless [awake] animation, calm mode or the motion level
// says no.
func (m *OS) SetKeepAwake(mode string) tea.Cmd {
	m.keepAwake.asked = true
	if mode != config.KeepAwakeOff {
		m.startAwakeAnim()
	}
	build := ""
	if m.DaemonClient != nil {
		build = m.DaemonClient.ClientVersion()
	}
	return func() tea.Msg {
		client, err := session.DialVerbClientAs(build)
		if err != nil {
			return keepAwakeSetMsg{mode: mode, err: err}
		}
		defer func() { _ = client.Close() }()
		raw, err := client.CallWithTimeout("set-keep-awake", map[string]any{"mode": mode}, 5*time.Second)
		if err != nil {
			return keepAwakeSetMsg{mode: mode, err: err}
		}
		var out struct {
			SaveError string `json:"save_error"`
			Error     string `json:"error"`
		}
		_ = jsonx.Unmarshal(raw, &out)
		return keepAwakeSetMsg{mode: mode, saveErr: out.SaveError, holdErr: out.Error}
	}
}

func (m *OS) handleKeepAwakeSet(msg keepAwakeSetMsg) {
	if msg.holdErr != "" {
		m.stopAwakeAnim()
	}
	switch {
	case msg.err != nil:
		m.keepAwake.asked = false
		m.stopAwakeAnim()
		m.ShowNotification("Keep awake did not change: "+msg.err.Error(), "error", 2*m.Settings.NotificationDuration)
	case msg.saveErr != "":
		m.ShowNotification("Keep awake changed until the daemon stops. config.toml was not written: "+msg.saveErr, "warning", 2*m.Settings.NotificationDuration)
	}
}

type awakeCellState int

const (
	awakeCellOff awakeCellState = iota
	awakeCellArmed
	awakeCellHeld
	awakeCellFailed
)

func (m *OS) awakeCellState() awakeCellState {
	p := m.keepAwake.p
	switch {
	case p.Mode == config.KeepAwakeOff:
		return awakeCellOff
	case p.Error != "":
		return awakeCellFailed
	case p.Held:
		return awakeCellHeld
	}
	return awakeCellArmed
}

func (m *OS) awakeGlyph(lit bool) string {
	if m.Settings.NerdFontsOff() {
		return awakeGlyphASCII
	}
	if lit {
		return awakeGlyphOn
	}
	return awakeGlyphOff
}

func (m *OS) dockAwakeCell() string {
	if !m.keepAwake.known {
		return ""
	}
	pal := m.surfaceUIPtr(surfaceDock)
	state := m.awakeCellState()
	glyph := m.awakeGlyph(state != awakeCellOff)
	switch state {
	case awakeCellHeld:
		if pal.Depth == chromekit.Depth16 {
			return pal.Mark(renderDockCell(glyph, config.DockCellStyle{}, pal), chromekit.RowState{Cursor: true, Focused: true})
		}
		return overlay.BoldText(pal.Accent, theme.Readable(pal.PillFg, pal.Accent),
			true, " "+glyph+" ")
	case awakeCellArmed:
		return sgrFg(theme.Readable(pal.AccentBright, pal.Canvas), " "+glyph+" ")
	case awakeCellFailed:
		return sgrFg(theme.Readable(pal.Warning, pal.Canvas), " "+glyph+" ")
	}
	return sgrFg(theme.Readable(pal.FgDim, pal.Canvas), " "+glyph+" ")
}

func (m *OS) keepAwakeLines() []string {
	p := m.keepAwake.p
	var lines []string
	switch p.Mode {
	case config.KeepAwakeOff:
		return []string{
			"Keep awake is off. The computer sleeps as its own settings say.",
			"Click to keep it awake while a pane is busy.",
		}
	case config.KeepAwakeBusy:
		lines = append(lines, "Keep awake is on while a pane runs a command or an agent works.")
	case config.KeepAwakeAgents:
		lines = append(lines, "Keep awake is on while an agent works.")
	default:
		lines = append(lines, "Keep awake is on until you turn it off.")
	}
	switch {
	case p.Error != "":
		lines = append(lines, "The computer is not held awake: "+p.Error)
	case p.Held:
		lines = append(lines, "The computer stays awake now"+awakeWhy(p)+awakeSince(p.Since)+".")
		if p.Mode == config.KeepAwakeBusy {
			lines = append(lines, "The hold ends 15 seconds after the last busy pane stops.")
		}
	case p.Mode == config.KeepAwakeAgents:
		lines = append(lines, "No agent is working. The computer can sleep.")
	case p.Mode == config.KeepAwakeBusy && (p.Busy > 0 || p.Working > 0):
		lines = append(lines, "A pane is busy. Keep awake waits three seconds before it starts.")
	default:
		lines = append(lines, "No pane is busy. The computer can sleep.")
	}
	if lid := awakeLidLine(p); lid != "" {
		lines = append(lines, lid)
	}
	return append(lines, "Click to turn it off.")
}

func awakeWhy(p session.KeepAwakePayload) string {
	switch {
	case p.Mode == config.KeepAwakeBusy && p.Busy == 1:
		return ": 1 pane is busy"
	case p.Mode == config.KeepAwakeBusy && p.Busy > 1:
		return fmt.Sprintf(": %d panes are busy", p.Busy)
	case p.Mode == config.KeepAwakeAgents && p.Working == 1:
		return ": 1 agent works"
	case p.Mode == config.KeepAwakeAgents && p.Working > 1:
		return fmt.Sprintf(": %d agents work", p.Working)
	}
	return ""
}

func awakeSince(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return ", since " + t.Local().Format("15:04")
}

func awakeLidLine(p session.KeepAwakePayload) string {
	switch p.OS {
	case "darwin":
		if !p.Held {
			return ""
		}
		switch p.Power {
		case "ac":
			return "On the power adapter, the Mac stays awake with the lid closed."
		case "battery":
			return "On battery, the Mac sleeps when you close the lid."
		}
		return "On battery, a Mac sleeps when you close the lid."
	case "linux":
		if p.Power == "" {
			return ""
		}
		return "A closed lid can still suspend this computer. logind decides that."
	}
	return ""
}

func (m *OS) awakeHit() (dockCustomHit, bool) {
	for _, h := range m.dockCustomHits {
		if h.Name == config.DockComponentAwake {
			return h, true
		}
	}
	return dockCustomHit{}, false
}

// DockAwakeHoverAt arms the cup's tooltip while the pointer is on the cup.
func (m *OS) DockAwakeHoverAt(x, y int) bool {
	x, y = m.ScreenPoint(x, y)
	if m.DockCustomComponentAt(x, y) != config.DockComponentAwake {
		if m.Tooltip.Source == tooltipDockAwake {
			m.tooltipClear()
		}
		return false
	}
	m.tooltipTrack(tooltipDockAwake, 0)
	return true
}

func (m *OS) renderDockAwakeTooltip() *lipgloss.Layer {
	if !m.tooltipVisible(tooltipDockAwake) || !m.keepAwake.known {
		return nil
	}
	h, ok := m.awakeHit()
	if !ok {
		return nil
	}
	m.Tooltip.Shown = true
	pal := theme.UIPtr()
	room := m.GetRenderWidth()
	lines := m.keepAwakeLines()
	width := 0
	for _, l := range lines {
		width = max(width, lipgloss.Width(l))
	}
	const padX = 2
	width = min(width, max(room-2*padX, 1))
	pad := strings.Repeat(" ", padX)
	text := lipgloss.NewStyle().Background(pal.Surface).Foreground(pal.Fg)
	dim := lipgloss.NewStyle().Background(pal.Surface).Foreground(pal.FgDim)
	blank := text.Render(strings.Repeat(" ", width+2*padX))
	rows := make([]string, 0, len(lines)+2)
	rows = append(rows, blank)
	for i, l := range lines {
		l = overlay.Truncate(l, width)
		ink := text
		if i == len(lines)-1 && len(lines) > 1 {
			ink = dim
		}
		rows = append(rows, ink.Render(pad+l+strings.Repeat(" ", width-lipgloss.Width(l))+pad))
	}
	rows = append(rows, blank)
	label := strings.Join(rows, "\n")
	return tooltipLayer(label, overlay.Rect{X0: h.X0, Y0: h.Y, X1: h.X1, Y1: h.Y + 1}, m.dockTooltipSide(), m.screenRect(), "dock-awake-tooltip")
}
