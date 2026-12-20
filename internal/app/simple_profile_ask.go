package app

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
)

const overlayKindSimpleAsk = "simpleask"

const simpleAskWidth = 60

const (
	simpleAskRowUse = iota
	simpleAskRowKeep
	simpleAskRows
)

type simpleAsk struct {
	open      bool
	overrides []config.ProfileOverride
	selected  int
}

type simpleOverridesMsg struct {
	overrides []config.ProfileOverride
	err       error
}

// SimpleAskOpen reports whether the dialog owns the keyboard.
func (m *OS) SimpleAskOpen() bool { return m.simpleAsk.open }

// CloseSimpleAsk closes the dialog. Nothing is written.
func (m *OS) CloseSimpleAsk() { m.simpleAsk = simpleAsk{} }

func (m *OS) turnOnSimple() tea.Cmd {
	return func() tea.Msg {
		path, err := config.GetConfigPath()
		if err != nil {
			return simpleOverridesMsg{err: err}
		}
		o, err := config.SimpleOverrides(path)
		return simpleOverridesMsg{overrides: o, err: err}
	}
}

func (m *OS) handleSimpleOverrides(msg simpleOverridesMsg) tea.Cmd {
	if msg.err != nil || len(msg.overrides) == 0 {
		return m.writeProfile(config.ProfileSimple, nil, "")
	}
	m.simpleAsk = simpleAsk{open: true, overrides: msg.overrides}
	return nil
}

// SimpleAskSelect puts the cursor on a row, as a hover does.
func (m *OS) SimpleAskSelect(idx int) {
	if idx >= 0 && idx < simpleAskRows {
		m.simpleAsk.selected = idx
	}
}

// SimpleAskKey handles a key while the dialog is open.
func (m *OS) SimpleAskKey(key string) tea.Cmd {
	a := &m.simpleAsk
	if !a.open || m.ProcessingRemoteKeys || m.pressingTapeKeys {
		return nil
	}
	if delta, ok := listDelta(m.ListKeys, key, simpleAskRows); ok {
		a.selected = min(max(a.selected+delta, 0), simpleAskRows-1)
		return nil
	}
	switch key {
	case "esc", "q":
		m.CloseSimpleAsk()
	case "shift+tab":
		a.selected = max(a.selected-1, 0)
	case "tab":
		a.selected = min(a.selected+1, simpleAskRows-1)
	case "enter":
		return m.SimpleAskActivate(a.selected)
	}
	return nil
}

// SimpleAskActivate answers with row idx, from enter or a click. Both rows
// turn the Simple controls on. The first one also takes the listed keys out
// of the config file.
func (m *OS) SimpleAskActivate(idx int) tea.Cmd {
	a := m.simpleAsk
	if !a.open {
		return nil
	}
	m.CloseSimpleAsk()
	n := len(a.overrides)
	if idx == simpleAskRowUse {
		return m.writeProfile(config.ProfileSimple, a.overrides,
			fmt.Sprintf("Simple controls are on. tuios removed %d %s from the config file.", n, plural.Word(n, "setting", "settings")))
	}
	return m.writeProfile(config.ProfileSimple, nil,
		fmt.Sprintf("Simple controls are on. %d of your settings stay in use.", n))
}

func (m *OS) renderSimpleAsk() (string, overlay.Geometry, []overlayRowHit) {
	a := &m.simpleAsk
	pal := m.overlayUI()
	bg := pal.Canvas
	width := overlay.DialogFitWidth(simpleAskWidth, m.modalRoomWidth())
	inner := max(width-2, 10)
	body := []string{dialogTitleLine("Use the Simple values?", max(width-1, 1), width, pal.Fg, bg)}
	text := func(s string) {
		for _, l := range wrapPlain(s, inner) {
			body = append(body, dialogBodyLine(l, width, pal.FgDim, bg))
		}
	}
	gap := func() { body = append(body, dialogBodyLine("", width, pal.FgDim, bg)) }
	gap()
	text("Your config file sets these. They stay in use instead of the Simple values:")
	for _, o := range a.overrides {
		body = append(body, dialogBodyLine(overlay.Truncate("  "+o.Label+" ("+o.Key()+")", inner), width, pal.Fg, bg))
	}
	gap()
	text("Use the Simple values removes these lines from the config file. Your other settings stay.")
	body = append(body, chromekit.Fill(overlay.Style(bg).Render(" ")+overlay.DashRule(max(width-2, 0), bg, pal), width, bg))
	top := len(body)
	body = append(body,
		dialogAnswerRow("Use the Simple values", a.selected == simpleAskRowUse, false, width, pal),
		dialogAnswerRow("Keep my settings", a.selected == simpleAskRowKeep, false, width, pal))
	content, geo := overlay.Dialog{
		Title: "simple controls",
		Width: width,
		Body:  strings.Join(body, "\n"),
		Hints: []overlay.Hint{{Key: overlay.EnterKey(), Label: "choose"}, {Key: "esc", Label: "cancel"}},
	}.Render(pal)
	hits := make([]overlayRowHit, 0, simpleAskRows)
	for i := range simpleAskRows {
		y := geo.BodyY + top + i
		hits = append(hits, overlayRowHit{Rect: overlay.Rect{X0: 0, Y0: y, X1: geo.Width, Y1: y + 1}, Idx: i, Focus: i == a.selected})
	}
	return content, geo, hits
}
