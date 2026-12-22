package app

import (
	"fmt"
	"image/color"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/herdrplugin"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const overlayKindUpgradeConfirm = "upgradeconfirm"

const upgradeConfirmWidth = 66

const upgradeConfirmSettle = 500 * time.Millisecond

var upgradeConfirmRows = []string{"No", "Yes"}

type upgradeConfirmState struct {
	open     *session.AttentionItem
	selected int
	openedAt time.Time
	sent     bool
	scroll   int
	page     int
}

// UpgradeConfirmOpen reports whether the dialog owns the keyboard.
func (m *OS) UpgradeConfirmOpen() bool { return m.upgradeConfirm.open != nil }

func (m *OS) syncUpgradeConfirm() {
	st := &m.upgradeConfirm
	if st.open != nil && m.inboxIndex(st.open.ID) < 0 {
		*st = upgradeConfirmState{}
	}
	if st.open != nil || m.AttachedHost != "" || m.DaemonClient == nil || !m.DaemonClient.UpgradeDialog || m.DaemonClient.HumanNonce() == "" {
		return
	}
	for _, it := range m.Inbox.Items {
		if (it.Upgrade != nil || (it.Plugin != nil && m.DaemonClient.PluginDialog)) && it.Host == "" && it.RequestID != "" {
			*st = upgradeConfirmState{open: &it, openedAt: time.Now()}
			return
		}
	}
}

// UpgradeConfirmKey handles a key while the dialog is open.
func (m *OS) UpgradeConfirmKey(key string) tea.Cmd {
	st := &m.upgradeConfirm
	if st.open == nil || m.ProcessingRemoteKeys || m.pressingTapeKeys || time.Since(st.openedAt) < upgradeConfirmSettle {
		return nil
	}
	switch key {
	case "down", "right":
		st.selected = 1
	case "enter":
		return m.upgradeConfirmAnswer(st.selected)
	case "esc", "n":
		return m.upgradeConfirmAnswer(0)
	case "pgdown":
		st.selected, st.scroll = 0, st.scroll+st.page
	case "pgup":
		st.selected, st.scroll = 0, max(st.scroll-st.page, 0)
	default:
		st.selected = 0
	}
	return nil
}

func (m *OS) upgradeConfirmAnswer(idx int) tea.Cmd {
	st := &m.upgradeConfirm
	if st.sent {
		return nil
	}
	st.sent, st.selected = true, idx
	return m.inboxAnswerAskCmd(*st.open, upgradeConfirmRows[idx], map[string]any{"upgrade_dialog": true})
}

func (m *OS) renderUpgradeConfirm() (string, overlay.Geometry, []overlayRowHit) {
	st := &m.upgradeConfirm
	it := st.open
	if it.Plugin != nil {
		return m.renderPluginConfirm()
	}
	pal := m.overlayUI()
	bg := pal.Canvas
	width := overlay.DialogFitWidth(upgradeConfirmWidth, m.modalRoomWidth())
	inner := max(width-2, 1)

	var body []string
	text := func(s string, ink color.Color) {
		for _, l := range wrapPlain(s, inner) {
			body = append(body, dialogBodyLine(l, width, ink, bg))
		}
	}
	body = append(body, dialogTitleLine("Upgrade the daemon?", inner, width, pal.Fg, bg))
	body = append(body, dialogBodyLine("", width, pal.FgDim, bg))
	who := inboxWho(*it)
	if it.Window != "" {
		who += " (pane " + shortID(it.Window) + " in session " + printableTitle(it.Session) + ")"
	}
	text(who+" asks to run the daemon as this binary, version "+it.Upgrade.Version+":", pal.Fg)
	for _, l := range breakEvery(it.Upgrade.Binary, inner-2) {
		body = append(body, dialogBodyLine("  "+l, width, pal.Warn, bg))
	}
	body = append(body, dialogBodyLine("", width, pal.FgDim, bg))
	if n := len(it.Upgrade.CloseExited); n > 0 {
		text(fmt.Sprintf("It closes %d exited %s on other machines:", n, plural.Word(n, "pane", "panes")), pal.Fg)
		for _, label := range it.Upgrade.CloseExited {
			text("  "+printableTitle(label), pal.Warn)
		}
		body = append(body, dialogBodyLine("", width, pal.FgDim, bg))
	}
	head := len(body)
	text("Every pane keeps running. The binary gets every pane's terminal. Say yes only if you asked for it.", pal.FgDim)
	note := "Down moves to Yes, any other key back to No. Enter chooses."
	if st.sent {
		note = "Sending your answer..."
	}
	body = append(body, dialogBodyLine(note, width, pal.FgMute, bg))
	body = append(body, chromekit.Fill(overlay.Style(bg).Render(" ")+overlay.DashRule(max(width-2, 0), bg, pal), width, bg))
	for i, label := range upgradeConfirmRows {
		body = append(body, dialogAnswerRow(label, st.selected == i, i == 1 && st.selected == i, width, pal))
	}
	hints := []overlay.Hint{{Key: overlay.EnterKey(), Label: "choose"}, {Key: "esc", Label: "no"}}
	content, geo, _ := m.renderAskPanel(m.fitConfirmBody(body, head, width, pal), hints, width, pal)
	return content, geo, nil
}

func (m *OS) fitConfirmBody(body []string, head, width int, pal chromekit.Palette) []string {
	const title = 2
	st := &m.upgradeConfirm
	over := len(body) + 3 - m.askPanelRoom()
	if over <= 0 {
		st.scroll, st.page = 0, 0
		return body
	}
	details := body[title:head]
	st.page = max(len(details)-over-2, 1)
	st.scroll = min(st.scroll, max(len(details)-st.page, 0))
	last := min(st.scroll+st.page, len(details))
	more := fmt.Sprintf("Lines %d to %d of %d. PgDn and PgUp show the rest.", st.scroll+1, last, len(details))
	out := append(slices.Clone(body[:title]), details[st.scroll:last]...)
	out = append(out, dialogBodyLine(more, width, pal.Warn, pal.Canvas), dialogBodyLine("", width, pal.FgDim, pal.Canvas))
	return append(out, body[head:]...)
}

func (m *OS) renderPluginConfirm() (string, overlay.Geometry, []overlayRowHit) {
	st := &m.upgradeConfirm
	it := st.open
	a := it.Plugin
	pal := m.overlayUI()
	bg := pal.Canvas
	width := overlay.DialogFitWidth(pluginApprovalWidth, m.modalRoomWidth())
	inner := max(width-2, 1)

	var body []string
	line := func(s string, ink color.Color) { body = append(body, dialogBodyLine(s, width, ink, bg)) }
	text := func(s string, ink color.Color) {
		for _, l := range wrapPlain(s, inner) {
			line(l, ink)
		}
	}
	name := herdrplugin.ShownName(a.Name)
	if name == "" {
		name = a.ID
	}
	body = append(body, chromekit.Fill(overlay.Style(bg).Render(" ")+
		overlay.Style(bg).Foreground(pal.Fg).Bold(true).Render(overlay.Truncate(session.PluginChangeQuestion(a.Change, name), inner)), width, bg))
	line("", pal.FgDim)
	who := inboxWho(*it)
	if it.Window != "" {
		who += " (pane " + shortID(it.Window) + " in session " + printableTitle(it.Session) + ")"
	}
	text(who+" asks to "+a.Change+" this plugin:", pal.Fg)
	pluginAskLines(&a.PluginApprovalAsk, inner, pal, line)
	line("", pal.FgDim)
	head := len(body)
	text("Say yes only if you asked for it.", pal.FgDim)
	note := "Down moves to Yes, any other key back to No. Enter chooses."
	if st.sent {
		note = "Sending your answer..."
	}
	line(note, pal.FgMute)
	body = append(body, chromekit.Fill(overlay.Style(bg).Render(" ")+overlay.DashRule(max(width-2, 0), bg, pal), width, bg))
	for i, label := range upgradeConfirmRows {
		body = append(body, dialogAnswerRow(label, st.selected == i, i == 1 && st.selected == i, width, pal))
	}
	hints := []overlay.Hint{{Key: overlay.EnterKey(), Label: "choose"}, {Key: "esc", Label: "no"}}
	content, geo, _ := m.renderAskPanel(m.fitConfirmBody(body, head, width, pal), hints, width, pal)
	return content, geo, nil
}

func breakEvery(s string, width int) []string {
	width = max(width, 1)
	var out []string
	var line strings.Builder
	lineW := 0
	for s != "" {
		cluster, w := ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth)
		if cluster == "" {
			break
		}
		if lineW+w > width && lineW > 0 {
			out = append(out, line.String())
			line.Reset()
			lineW = 0
		}
		line.WriteString(cluster)
		lineW += w
		s = s[len(cluster):]
	}
	return append(out, line.String())
}
