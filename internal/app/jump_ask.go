package app

import (
	"encoding/json"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const overlayKindJumpAsk = "jumpask"

const (
	jumpAskWidth   = 60
	jumpAskQuiet   = 3 * time.Second
	jumpAskTimeout = 10 * time.Second
	jumpAskNameMax = 256
)

const (
	jumpAskRowStay = iota
	jumpAskRowGo
	jumpAskRows
)

type jumpAsk struct {
	open, busy                bool
	from, host, session, pane string
	paneName                  string
	selected                  int
}

type jumpCheckedMsg struct {
	gen          uint64
	yes          bool
	pane, called string
	stale        string
}

// JumpAskOpen reports whether the dialog owns the keyboard.
func (m *OS) JumpAskOpen() bool { return m.jumpAsk.open }

// CloseJumpAsk closes the dialog. The view stays as it is.
func (m *OS) CloseJumpAsk() {
	m.jumpAsk = jumpAsk{}
	m.jumpAskGen++
	m.jumpAskQuietUntil = time.Now().Add(jumpAskQuiet)
}

func (m *OS) askJump(args []string) (tea.Cmd, string) {
	arg := func(i int) string {
		if i < len(args) {
			return args[i]
		}
		return ""
	}
	a := jumpAsk{busy: true, from: m.attachedMachine(), session: arg(0), host: arg(1), pane: arg(4)}
	if a.host == "" || a.host == federation.LocalHostName {
		a.host = a.from
	}
	switch {
	case a.session == "":
		return nil, "name the session to go to"
	case arg(2) != "":
		return nil, "--create does not work through another machine. Create the session first, then run the command without --create"
	case max(len(a.session), len(a.host), len(a.pane)) > jumpAskNameMax:
		return nil, "the name is too long"
	case m.jumpAsk.open || m.jumpAsk.busy:
		return nil, "the client already asks about a session. Answer that question first"
	case time.Now().Before(m.jumpAskQuietUntil):
		return nil, "the client answered a question a moment ago. Run the command again in a few seconds"
	}
	m.jumpAsk = a
	m.jumpAskGen++
	return m.checkJump(false), ""
}

func (m *OS) checkJump(yes bool) tea.Cmd {
	a, gen := m.jumpAsk, m.jumpAskGen
	stale := ""
	switch {
	case a.host == m.attachedMachine():
	case !m.knownHost(a.host):
		stale = "This machine has no host named " + printableTitle(a.host) + ". Add it with 'tuios hosts add'."
	case !m.hostIsUp(a.host):
		stale = "tuios is not connected to " + printableTitle(a.host) + ". Run 'tuios hosts' to see why."
	}
	if stale != "" {
		return func() tea.Msg { return jumpCheckedMsg{gen: gen, yes: yes, stale: stale} }
	}
	call := m.machineCaller(a.host)
	return func() tea.Msg {
		raw, err := call("list-windows", map[string]any{"session": a.session}, jumpAskTimeout)
		return jumpTarget(a, raw, err, jumpCheckedMsg{gen: gen, yes: yes})
	}
}

func (m *OS) knownHost(name string) bool {
	for _, h := range m.FederationHosts {
		if h.Name == name {
			return true
		}
	}
	return false
}

func jumpTarget(a jumpAsk, raw json.RawMessage, err error, msg jumpCheckedMsg) jumpCheckedMsg {
	where := printableTitle(a.session) + " on " + printableTitle(a.host)
	if session.VerbErrCode(err) == session.ErrVerbSessionNotFound {
		msg.stale = "There is no session " + where + "."
		return msg
	}
	if refusal := linkRefusal(a.host, err); refusal != "" {
		msg.stale = refusal
		return msg
	}
	var list struct {
		Windows []struct {
			ID   string `json:"window_id"`
			Name string `json:"display_name"`
		} `json:"windows"`
	}
	if err == nil {
		err = jsonx.Unmarshal(raw, &list)
	}
	if err != nil {
		msg.stale = "tuios could not read session " + where + ". Run the command again."
		return msg
	}
	if a.pane == "" {
		return msg
	}
	named := 0
	for _, w := range list.Windows {
		if w.ID == a.pane || len(a.pane) >= 8 && strings.HasPrefix(w.ID, a.pane) {
			msg.pane, msg.called = w.ID, w.Name
			return msg
		}
		if w.Name == a.pane {
			msg.pane, msg.called = w.ID, w.Name
			named++
		}
	}
	switch named {
	case 0:
		msg.stale = "There is no pane " + printableTitle(a.pane) + " in session " + where + "."
	case 1:
	default:
		msg.stale = "Session " + where + " has more than one pane named " + printableTitle(a.pane) + ". Use the pane ID."
	}
	return msg
}

func (m *OS) applyJumpChecked(msg jumpCheckedMsg) tea.Cmd {
	if msg.gen != m.jumpAskGen || !m.jumpAsk.busy {
		return nil
	}
	if msg.stale != "" {
		m.CloseJumpAsk()
		m.ShowNotification(msg.stale+" Your view did not change.", "warning", m.Settings.NotificationWarningDuration)
		return nil
	}
	a := &m.jumpAsk
	a.busy, a.pane, a.paneName = false, msg.pane, printableTitle(msg.called)
	if a.pane != "" && isDefaultTitle(a.paneName, a.pane) {
		a.paneName = shortPaneID(a.pane)
	}
	if !msg.yes {
		a.open, a.selected = true, jumpAskRowStay
		m.MarkAllDirty()
		return nil
	}
	to := *a
	m.CloseJumpAsk()
	m.jumpTo(to.host, to.session, to.pane)
	return m.TakeSidebarCmd()
}

func (m *OS) jumpTo(host, name, pane string) {
	m.sidebarLeaveForJump()
	if host != "" && host != m.attachedMachine() {
		m.openRemoteSessionAt(host, name, 0, pane)
		return
	}
	if name != m.SessionName && !m.openSession("", name) {
		return
	}
	m.focusSwitchTarget(0, pane)
	m.MarkAllDirty()
}

func (m *OS) focusNamedPane(pane string) {
	for _, w := range m.Windows {
		if w.ID == pane || len(pane) >= 8 && strings.HasPrefix(w.ID, pane) || w.CustomName == pane {
			m.focusSwitchTarget(0, w.ID)
			m.SyncStateToDaemon()
			return
		}
	}
	m.ShowNotification("There is no pane "+printableTitle(pane)+" in this session.", "warning", m.Settings.NotificationWarningDuration)
}

func switchPaneArg(args []string) string {
	if len(args) > 4 {
		return args[4]
	}
	return ""
}

func shortPaneID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// JumpAskSelect puts the cursor on a row, as a hover does.
func (m *OS) JumpAskSelect(idx int) {
	if idx >= 0 && idx < jumpAskRows {
		m.jumpAsk.selected = idx
	}
}

// JumpAskKey handles a key while the dialog is open. A key that a tape or the
// other machine sends does nothing, so only the person answers.
func (m *OS) JumpAskKey(key string) tea.Cmd {
	a := &m.jumpAsk
	if !a.open || m.ProcessingRemoteKeys || m.pressingTapeKeys {
		return nil
	}
	if delta, ok := listDelta(m.ListKeys, key, jumpAskRows); ok {
		a.selected = min(max(a.selected+delta, 0), jumpAskRows-1)
		return nil
	}
	switch key {
	case "esc", "q":
		m.CloseJumpAsk()
	case "shift+tab":
		a.selected = max(a.selected-1, 0)
	case "tab":
		a.selected = min(a.selected+1, jumpAskRows-1)
	case "enter":
		return m.JumpAskActivate(a.selected)
	}
	return nil
}

// JumpAskActivate answers with row idx, from enter or a click. A yes reads the
// target once more before the client goes there.
func (m *OS) JumpAskActivate(idx int) tea.Cmd {
	if !m.jumpAsk.open {
		return nil
	}
	if idx != jumpAskRowGo {
		m.CloseJumpAsk()
		return nil
	}
	m.jumpAsk.open, m.jumpAsk.busy = false, true
	return m.checkJump(true)
}

func (m *OS) renderJumpAsk() (string, overlay.Geometry, []overlayRowHit) {
	a := &m.jumpAsk
	pal := m.overlayUI()
	bg := pal.Canvas
	width := overlay.DialogFitWidth(jumpAskWidth, m.modalRoomWidth())
	inner := max(width-2, 10)
	name, host := printableTitle(a.session), printableTitle(a.host)
	body := []string{dialogTitleLine("Go to "+name+" on "+host+"?", max(width-1, 1), width, pal.Fg, bg)}
	text := "A program on " + printableTitle(a.from) + " asks to show this session here."
	if a.paneName != "" {
		text = "A program on " + printableTitle(a.from) + " asks to show the pane " + a.paneName + " here."
	}
	for _, l := range wrapPlain(text, inner) {
		body = append(body, dialogBodyLine(l, width, pal.FgDim, bg))
	}
	body = append(body, chromekit.Fill(overlay.Style(bg).Render(" ")+overlay.DashRule(max(width-2, 0), bg, pal), width, bg))
	top := len(body)
	body = append(body,
		dialogAnswerRow("Stay here", a.selected == jumpAskRowStay, false, width, pal),
		dialogAnswerRow("Go to "+name, a.selected == jumpAskRowGo, false, width, pal))
	content, geo := overlay.Dialog{
		Title: "switch session",
		Width: width,
		Body:  strings.Join(body, "\n"),
		Hints: []overlay.Hint{{Key: overlay.EnterKey(), Label: "choose"}, {Key: "esc", Label: "cancel"}},
	}.Render(pal)
	hits := make([]overlayRowHit, 0, jumpAskRows)
	for i := range jumpAskRows {
		y := geo.BodyY + top + i
		hits = append(hits, overlayRowHit{Rect: overlay.Rect{X0: 0, Y0: y, X1: geo.Width, Y1: y + 1}, Idx: i, Focus: i == a.selected})
	}
	return content, geo, hits
}
