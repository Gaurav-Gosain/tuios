package app

import (
	"fmt"

	tea "charm.land/bubbletea/v2"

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
	pager     askPager
}

type simpleOverridesMsg struct {
	overrides []config.ProfileOverride
	err       error
	press     int
}

// SimpleAskOpen reports whether the dialog owns the keyboard.
func (m *OS) SimpleAskOpen() bool { return m.simpleAsk.open }

// CloseSimpleAsk closes the dialog. Nothing is written.
func (m *OS) CloseSimpleAsk() { m.simpleAsk = simpleAsk{} }

func (m *OS) turnOnSimple() tea.Cmd {
	press := m.personPress()
	return func() tea.Msg {
		path, err := config.GetConfigPath()
		if err != nil {
			return simpleOverridesMsg{err: err}
		}
		o, err := config.SimpleOverrides(path)
		return simpleOverridesMsg{overrides: o, err: err, press: press}
	}
}

func (m *OS) handleSimpleOverrides(msg simpleOverridesMsg) tea.Cmd {
	if msg.err != nil {
		m.ShowNotification("tuios cannot check your settings. Check the config file and try again. "+msg.err.Error(), "error", m.Settings.NotificationErrorDuration)
		return nil
	}
	if len(msg.overrides) == 0 {
		return m.writeProfile(config.ProfileSimple, nil, "")
	}
	m.dialogKeys.asked = msg.press
	m.simpleAsk = simpleAsk{open: true, overrides: msg.overrides, selected: simpleAskRowKeep}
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
	switch key {
	case "pgdown":
		a.pager.next()
		return nil
	case "pgup":
		a.pager.back()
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
	if idx == simpleAskRowUse && a.pager.unread() {
		m.simpleAsk.pager.next()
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
	pal := m.dialogUI(overlayKindSimpleAsk)
	bg := pal.Canvas
	width := overlay.DialogFitWidth(simpleAskWidth, m.modalRoomWidth())
	inner := max(width-2, 1)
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
		text("  " + o.Label + " (" + o.Key() + ")")
	}
	gap()
	text("Choose \"Use the Simple values\" to remove these settings from your file.")
	room := m.GetRenderHeight() - answerDialogFrame - simpleAskRows
	if len(body) > room {
		body = withoutEmptyLines(body)
	}
	if len(body) > room {
		page := a.pager.show(body[1:], room-2)
		body = append(body[:1:1], page...)
		body = append(body, dialogBodyLine(a.pager.position("PgDn", width), width, pal.Warn, bg))
	} else {
		a.pager.show(body[1:], len(body)-1)
	}
	return m.renderAnswerDialog(overlay.Dialog{Title: "Simple controls", Width: width, Hints: answerHints("cancel")},
		body, answerRows([]string{"Use the Simple values", "Keep my settings"}, a.selected, -1, width, pal), pal)
}
