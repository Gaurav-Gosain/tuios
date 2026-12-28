package app

import (
	"fmt"
	"image/color"
	"strings"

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

var upgradeConfirmRows = []string{"No", "Yes"}

type upgradeConfirmState struct {
	open     *session.AttentionItem
	selected int
	sent     bool
	pager    askPager
	hidden   string
}

// UpgradeConfirmOpen reports whether the dialog owns the keyboard.
func (m *OS) UpgradeConfirmOpen() bool { return m.upgradeConfirm.open != nil }

func (m *OS) syncUpgradeConfirm() {
	st := &m.upgradeConfirm
	if st.open != nil && m.inboxIndex(st.open.ID) < 0 {
		*st = upgradeConfirmState{hidden: st.hidden}
	}
	if st.open != nil || m.AttachedHost != "" || m.DaemonClient == nil || !m.DaemonClient.UpgradeDialog || m.DaemonClient.HumanNonce() == "" {
		return
	}
	for _, it := range m.Inbox.Items {
		if (it.Upgrade != nil || (it.Plugin != nil && m.DaemonClient.PluginDialog)) && it.Host == "" && it.RequestID != "" && it.RequestID != st.hidden {
			*st = upgradeConfirmState{open: &it, hidden: st.hidden}
			return
		}
	}
}

// UpgradeConfirmKey handles a key while the dialog is open.
func (m *OS) UpgradeConfirmKey(key string) tea.Cmd {
	st := &m.upgradeConfirm
	if st.open == nil || m.ProcessingRemoteKeys || m.pressingTapeKeys {
		return nil
	}
	switch key {
	case "down", "right":
		if st.pager.unread() {
			st.selected = 0
			st.pager.next()
			return nil
		}
		st.selected = 1
	case "enter":
		if st.selected != 0 && st.pager.unread() {
			st.selected = 0
			return nil
		}
		return m.upgradeConfirmAnswer(st.selected)
	case "esc", "n":
		return m.upgradeConfirmAnswer(0)
	case "pgdown":
		st.selected = 0
		st.pager.next()
	case "pgup":
		st.selected = 0
		st.pager.back()
	default:
		st.selected = 0
	}
	return nil
}

func (m *OS) upgradeConfirmAnswer(idx int) tea.Cmd {
	st := &m.upgradeConfirm
	st.sent, st.selected = true, idx
	return m.inboxAnswerAskCmd(*st.open, upgradeConfirmRows[idx], map[string]any{"upgrade_dialog": true})
}

func (m *OS) renderUpgradeConfirm() (string, overlay.Geometry, []overlayRowHit) {
	st := &m.upgradeConfirm
	it := st.open
	if it.Plugin != nil {
		return m.renderPluginConfirm()
	}
	pal := m.dialogUI(overlayKindUpgradeConfirm)
	bg := pal.Canvas
	width := overlay.DialogFitWidth(upgradeConfirmWidth, m.modalRoomWidth())
	inner := max(width-2, 1)

	var details []string
	line := func(s string, ink color.Color) { details = append(details, dialogBodyLine(s, width, ink, bg)) }
	text := func(s string, ink color.Color) {
		for _, l := range wrapPlain(s, inner) {
			line(l, ink)
		}
	}
	text(askingPane(*it)+" asks to run the daemon as this binary, version "+it.Upgrade.Version+":", pal.Fg)
	for _, l := range breakEvery(it.Upgrade.Binary, inner-2) {
		line("  "+l, pal.Warn)
	}
	if name := askingName(*it); name != "" {
		text(strings.TrimSpace(name), pal.FgDim)
	}
	line("", pal.FgDim)
	if n := len(it.Upgrade.CloseExited); n > 0 {
		text(fmt.Sprintf("It closes %d exited %s on other machines:", n, plural.Word(n, "pane", "panes")), pal.Fg)
		for _, label := range it.Upgrade.CloseExited {
			text("  "+printableTitle(label), pal.Warn)
		}
		line("", pal.FgDim)
	}
	text("Every pane keeps running. The binary gets every pane's terminal.", pal.FgDim)
	return m.renderConfirm("Upgrade the daemon?", nil, details, width, pal)
}

func (m *OS) renderConfirm(title string, pinned, details []string, width int, pal *chromekit.Palette) (string, overlay.Geometry, []overlayRowHit) {
	st := &m.upgradeConfirm
	bg := pal.Canvas
	body, _ := m.askPanelBody(&st.pager, askBody{
		title:   []string{dialogTitleLine(title, max(width-2, 1), width, pal.Fg, bg)},
		pinned:  pinned,
		details: details,
		notes:   []string{dialogBodyLine("Say yes only if you asked for it.", width, pal.FgDim, bg)},
		keys:    "Down moves to Yes, any other key back to No. Enter chooses.",
		sent:    st.sent,
		labels:  upgradeConfirmRows,
		cursor:  &st.selected,
		risky:   true,
	}, width, pal)
	content, geo := m.renderAskPanel(body, []overlay.Hint{{Key: overlay.EnterKey(), Label: "choose"}, {Key: "esc", Label: "no"}}, width, pal)
	return content, geo, nil
}

func (m *OS) renderPluginConfirm() (string, overlay.Geometry, []overlayRowHit) {
	it := m.upgradeConfirm.open
	a := it.Plugin
	pal := m.dialogUI(overlayKindUpgradeConfirm)
	bg := pal.Canvas
	width := overlay.DialogFitWidth(pluginApprovalWidth, m.modalRoomWidth())
	inner := max(width-2, 1)

	var details, pinned []string
	line := func(s string, ink color.Color) { details = append(details, dialogBodyLine(s, width, ink, bg)) }
	name := herdrplugin.ShownName(a.Name)
	if name == "" {
		name = a.ID
	}
	pluginAskLines(&a.PluginApprovalAsk, inner, true, pal, line)
	if a.Claimed != "" {
		for _, l := range wrapPlain("The command says that it comes from "+printableRunes(a.Claimed)+". tuios did not check this.", inner) {
			line(l, pal.Warn)
		}
	}
	line("", pal.FgDim)
	for _, l := range wrapPlain(askingPane(*it)+" asks to "+a.Change+" this plugin."+askingName(*it), inner) {
		line(l, pal.Fg)
	}
	for _, s := range pluginPowers(&a.PluginApprovalAsk) {
		for _, l := range wrapPlain(s, inner) {
			pinned = append(pinned, dialogBodyLine(l, width, pal.Warn, bg))
		}
	}
	return m.renderConfirm(session.PluginChangeQuestion(a.Change, name), pinned, details, width, pal)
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
