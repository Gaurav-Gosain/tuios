package app

import (
	"image/color"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/listnav"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

const (
	overlayKindAccess = "access"

	accessDialogWidth = 66
	accessLabelWidth  = 16
	accessListRows    = 8
	accessNoticeWide  = 120
	accessNoticeRoom  = config.NotificationMaxWidth - notifChromeWidth - 10
	accessNoteRows    = 26
	accessSettle      = 500 * time.Millisecond
)

type accessState struct {
	open     bool
	list     bool
	listNav  listnav.State
	item     session.AttentionItem
	selected int
	readyAt  time.Time
	sent     bool
	pager    askPager

	noticed string
	seen    map[string]bool
}

// AccessOpen reports whether the access dialog owns the keyboard.
func (m *OS) AccessOpen() bool { return m.access.open }

// CloseAccess closes the dialog with no answer. The request stays in the
// Inbox.
func (m *OS) CloseAccess() {
	st := &m.access
	*st = accessState{noticed: st.noticed, seen: st.seen}
}

func isAccessNotice(t *NotifTarget) bool { return t != nil && t.Access }

func (m *OS) accessAsks() []session.AttentionItem {
	if m.AttachedHost != "" {
		return nil
	}
	var out []session.AttentionItem
	for _, it := range m.Inbox.Items {
		if it.Access != nil && it.Host == "" && it.RequestID != "" {
			out = append(out, it)
		}
	}
	return out
}

// OpenAccess opens the access dialog on the request with the Inbox id, or on
// the only one, or on the list of them. Only the person's own key or click
// opens it.
func (m *OS) OpenAccess(id string) {
	if m.notThePersonsKey() {
		m.ShowNotification(m.noNonceText(), "warning", m.Settings.NotificationDuration)
		return
	}
	asks := m.accessAsks()
	i := slices.IndexFunc(asks, func(it session.AttentionItem) bool { return it.ID == id })
	if i < 0 && len(asks) == 1 {
		i = 0
	}
	switch {
	case i >= 0:
		m.showAccessItem(asks[i], false)
	case len(asks) > 1:
		m.showAccessList()
	default:
		m.ShowNotification("This request for access has ended.", "info", m.Settings.NotificationDuration)
		return
	}
	m.clearAccessNotice()
	m.MarkAllDirty()
}

func (m *OS) showAccessItem(it session.AttentionItem, fromList bool) {
	st := &m.access
	st.open, st.list, st.item, st.selected, st.sent, st.pager = true, fromList, it, 0, false, askPager{}
	st.readyAt = time.Now().Add(accessSettle)
}

func (m *OS) showAccessList() {
	st := &m.access
	st.open, st.list, st.item, st.sent = true, true, session.AttentionItem{}, false
	st.readyAt = time.Now().Add(accessSettle)
}

func (m *OS) syncAccess() {
	st := &m.access
	asks := m.accessAsks()
	if st.open {
		m.syncAccessDialog(asks)
	}
	ids := make([]string, len(asks))
	fresh := false
	for i, it := range asks {
		ids[i] = it.RequestID
		fresh = fresh || !st.seen[it.RequestID]
	}
	key := strings.Join(ids, " ")
	if key == st.noticed {
		return
	}
	st.noticed = key
	st.seen = make(map[string]bool, len(ids))
	for _, id := range ids {
		st.seen[id] = true
	}
	had := m.clearAccessNotice()
	if len(asks) == 0 || (!fresh && !had) || (st.open && !fresh) {
		return
	}
	n := Notification{
		ID: createID(), Message: m.accessNoticeText(asks), Type: "info", StartTime: time.Now(),
		Sticky: true, Ambient: true, Target: &NotifTarget{Access: true},
	}
	m.Notifications = queueNotification(m.Notifications, n, n.StartTime)
	m.MarkAllDirty()
}

func (m *OS) syncAccessDialog(asks []session.AttentionItem) {
	st := &m.access
	if st.item.ID == "" {
		if len(asks) == 0 {
			m.CloseAccess()
		}
		st.listNav.Fit(len(asks), accessListRows)
		return
	}
	i := slices.IndexFunc(asks, func(it session.AttentionItem) bool { return it.ID == st.item.ID })
	switch {
	case i >= 0 && !sameAccessAsk(asks[i], st.item):
		m.showAccessItem(asks[i], st.list)
	case i >= 0:
		st.item = asks[i]
	case st.list && len(asks) > 0:
		m.showAccessList()
	default:
		m.CloseAccess()
	}
}

func sameAccessAsk(a, b session.AttentionItem) bool {
	return a.Summary == b.Summary && a.Name == b.Name && a.Session == b.Session && a.Window == b.Window &&
		slices.Equal(a.Options, b.Options) && reflect.DeepEqual(a.Access, b.Access)
}

func (m *OS) clearAccessNotice() bool {
	n := len(m.Notifications)
	m.Notifications = sortx.DeleteFunc(m.Notifications, func(n Notification) bool { return isAccessNotice(n.Target) })
	return len(m.Notifications) != n
}

func accessWho(it session.AttentionItem) string {
	if it.Access.Machine != "" {
		return printableTitle(it.Access.Machine)
	}
	if who := printableTitle(it.Access.Who); who != "" {
		return who
	}
	return "pane " + shortID(it.Window)
}

func accessQuestion(it session.AttentionItem) string {
	return "Let " + accessWho(it) + " " + printableTitle(it.Access.Wants) + "?"
}

func (m *OS) accessNoticeText(asks []session.AttentionItem) string {
	key := m.accessKeyText()
	if m.GetRenderWidth() < accessNoticeWide && key != "" {
		if len(asks) > 1 {
			return strconv.Itoa(len(asks)) + " requests for access. " + key
		}
		if asks[0].Access.Machine == "" {
			return "1 request for access. " + key
		}
		return overlay.Truncate(accessWho(asks[0]), 10) + " asks for access. " + key
	}
	if len(asks) > 1 {
		if key == "" {
			return strconv.Itoa(len(asks)) + " requests for access wait in the Inbox."
		}
		return strconv.Itoa(len(asks)) + " requests for access. " + key + " opens them."
	}
	tail := " " + key + " opens it."
	if key == "" {
		key, tail = "Click to open it.", " Click to open it."
	}
	asksFor := accessWho(asks[0]) + " asks for access."
	question := accessQuestion(asks[0])
	if asks[0].Access.Kind == session.AccessRestore {
		asksFor = "Your panes lost their access."
		question = asksFor
	}
	for _, text := range []string{question + tail, asksFor + tail} {
		if lipgloss.Width(text) <= accessNoticeRoom {
			return text
		}
	}
	return overlay.Truncate(asksFor, accessNoticeRoom-lipgloss.Width(key)-1) + " " + key
}

func (m *OS) accessKeyText() string {
	return contextMenuHint(m.KeybindRegistry, "prefix_jump_notif", &m.Settings, m.Mode)
}

func (m *OS) accessRowCount() int {
	if m.access.item.ID == "" {
		return len(m.accessAsks())
	}
	return len(m.access.item.Options)
}

func (m *OS) accessTakesInput() bool {
	return m.access.open && !m.access.sent && !m.notThePersonsKey() && !time.Now().Before(m.access.readyAt)
}

// AccessKey handles a key while the dialog is open. Down and Up move, Enter
// answers, Tab goes to the pane that asks, Esc closes with no answer, and any
// other key goes back to the first answer, which gives nothing. While a line of
// the request was not on the screen yet, Down shows the next lines.
func (m *OS) AccessKey(key string) tea.Cmd {
	st := &m.access
	if !m.accessTakesInput() {
		return nil
	}
	n := m.accessRowCount()
	if st.item.ID == "" {
		if delta, ok := listDelta(m.ListKeys, key, accessListRows); ok {
			st.listNav.Move(delta, n, accessListRows, false, nil)
			return nil
		}
		switch key {
		case "enter":
			return m.AccessActivate(st.listNav.Cursor)
		case "esc", "q":
			m.CloseAccess()
		}
		return nil
	}
	switch key {
	case "down":
		if st.pager.unread() {
			st.selected = 0
			st.pager.next()
			return nil
		}
		st.selected = min(st.selected+1, n-1)
	case "up":
		st.selected = max(st.selected-1, 0)
	case "pgdown":
		st.selected = 0
		st.pager.next()
	case "pgup":
		st.selected = 0
		st.pager.back()
	case "tab":
		if it := st.item; it.Window != "" {
			m.CloseAccess()
			m.inboxJump(it)
		}
	case "enter":
		return m.AccessActivate(st.selected)
	case "esc":
		if st.list && len(m.accessAsks()) > 1 {
			m.showAccessList()
			return nil
		}
		m.CloseAccess()
	default:
		st.selected = 0
	}
	return nil
}

// AccessSelect puts the cursor on a row, as a hover does.
func (m *OS) AccessSelect(idx int) {
	if !m.accessTakesInput() || idx < 0 || idx >= m.accessRowCount() {
		return
	}
	if m.access.item.ID == "" {
		m.access.listNav.Select(idx, m.accessRowCount(), accessListRows)
		return
	}
	if idx == 0 || !m.access.pager.unread() {
		m.access.selected = idx
	}
}

// AccessActivate opens request idx of the list, or answers the open request
// with its answer idx. Enter and a click both come here.
func (m *OS) AccessActivate(idx int) tea.Cmd {
	st := &m.access
	if !m.accessTakesInput() || idx < 0 || idx >= m.accessRowCount() {
		return nil
	}
	if st.item.ID == "" {
		m.showAccessItem(m.accessAsks()[idx], true)
		return nil
	}
	if idx > 0 && st.pager.unread() {
		st.selected = 0
		return nil
	}
	params := map[string]any{"upgrade_dialog": true}
	if agents := st.item.Access.Agents; len(agents) > 0 {
		prompts := make([]string, len(agents))
		for i, a := range agents {
			prompts[i] = a.Window + ":" + a.Prompt
		}
		params["prompts"] = prompts
	}
	cmd := m.inboxAnswerAskCmd(st.item, st.item.Options[idx], params)
	st.selected, st.sent = idx, cmd != nil
	return cmd
}

func (m *OS) accessAnswered(msg InboxAskAnsweredMsg) {
	if m.access.sent && (msg.Err != nil || !msg.Applied) {
		m.access.sent, m.access.selected = false, 0
	}
}

func (m *OS) renderAccess() (string, overlay.Geometry, []overlayRowHit) {
	st := &m.access
	if st.item.ID == "" {
		return m.renderAccessList()
	}
	it := st.item
	pal := m.overlayUI()
	bg := pal.Canvas
	width := overlay.DialogFitWidth(accessDialogWidth, m.modalRoomWidth())
	inner := max(width-2, 1)

	var title, details []string
	for _, l := range wrapPlain(printableTitle(it.Summary), inner) {
		title = append(title, dialogTitleLine(l, inner, width, pal.Fg, bg))
	}
	gap := func() { details = append(details, dialogBodyLine("", width, pal.FgDim, bg)) }
	text := func(s string, ink color.Color) {
		for _, l := range wrapPlain(s, inner) {
			details = append(details, dialogBodyLine(l, width, ink, bg))
		}
	}
	row := func(label, value string) {
		for i, l := range wrapPlain(value, max(inner-accessLabelWidth, 8)) {
			if i > 0 {
				label = ""
			}
			details = append(details, chromekit.Fill(overlay.Style(bg).Render(" ")+
				overlay.Style(bg).Foreground(pal.FgMute).Render(label+strings.Repeat(" ", max(accessLabelWidth-lipgloss.Width(label), 0)))+
				overlay.Style(bg).Foreground(pal.Fg).Render(l), width, bg))
		}
	}
	if it.Access.Machine != "" {
		row("Machine", accessWho(it))
	} else {
		label := "Agent"
		if it.Access.Kind == session.AccessRestore {
			label, it.Name = "Panes", ""
		}
		row(label, accessWho(it))
		if printableTitle(it.Name) != "" {
			row("Its name", session.QuotedAgentName(it.Name, 40))
		}
		row("Session", printableTitle(m.sessionTitle(it.Session)))
	}
	for i, a := range it.Access.Agents {
		label, who := "", printableTitle(a.Who)
		if i == 0 {
			label = "Waiting"
		}
		if printableTitle(a.Name) != "" {
			who += ", " + session.QuotedAgentName(a.Name, 40)
		}
		if a.Session != "" && a.Session != it.Session {
			who += ", session " + printableTitle(m.sessionTitle(a.Session))
		}
		row(label, who)
	}
	if it.Access.Reason != "" {
		row("The agent says", quotedReason(it.Access.Reason))
	}
	for _, w := range it.Access.NameWarnings {
		text(printableTitle(w), pal.Warn)
	}
	gap()
	for _, l := range it.Access.Meaning {
		text(printableTitle(l), pal.FgDim)
	}
	if it.Access.Warning != "" {
		text(printableTitle(it.Access.Warning), pal.Warn)
	}
	labels := make([]string, len(it.Options))
	for i, o := range it.Options {
		labels[i] = printableTitle(o)
	}
	esc := "answer later"
	if st.list && len(m.accessAsks()) > 1 {
		esc = "back"
	}
	keys := ""
	if m.askPanelRoom() >= accessNoteRows && it.Access.Kind != session.AccessRestore {
		keys = "You can change this later in Settings, Daemon, Access."
	}
	body, top := m.askPanelBody(&st.pager, askBody{
		title: title, details: details, keys: keys, sent: st.sent, labels: labels, cursor: &st.selected,
	}, width, pal)
	hints := []overlay.Hint{{Key: overlay.EnterKey(), Label: "choose"}}
	if it.Window != "" {
		hints = append(hints, overlay.Hint{Key: "tab", Label: "go to pane"})
	}
	return m.accessPanel(body, top, len(labels), 0, st.selected, append(hints, overlay.Hint{Key: "esc", Label: esc}), width, pal)
}

func (m *OS) renderAccessList() (string, overlay.Geometry, []overlayRowHit) {
	st := &m.access
	asks := m.accessAsks()
	st.listNav.Fit(len(asks), accessListRows)
	pal := m.overlayUI()
	width := overlay.DialogFitWidth(accessDialogWidth, m.modalRoomWidth())
	body := []string{
		dialogTitleLine(strconv.Itoa(len(asks))+" requests for access", max(width-2, 1), width, pal.Fg, pal.Canvas),
		dialogBodyLine("Open one to see what it means and to answer it.", width, pal.FgDim, pal.Canvas),
	}
	var labels []string
	from := st.listNav.Scroll
	for _, it := range asks[from:min(from+accessListRows, len(asks))] {
		labels = append(labels, overlay.Truncate(accessQuestion(it), max(width-4, 1)))
	}
	body = append(body, chromekit.Fill(overlay.Style(pal.Canvas).Render(" ")+overlay.DashRule(max(width-2, 0), pal.Canvas, pal), width, pal.Canvas))
	top := len(body)
	body = append(body, askAnswerRows(labels, from, st.listNav.Cursor, false, false, width, pal)...)
	return m.accessPanel(body, top, len(labels), from, st.listNav.Cursor, []overlay.Hint{{Key: overlay.EnterKey(), Label: "open"}, {Key: "esc", Label: "answer later"}}, width, pal)
}

func (m *OS) askPanelRoom() int {
	r := m.viewReserve()
	return m.GetRenderHeight() - r.Top - r.Bottom
}

func (m *OS) renderAskPanel(body []string, hints []overlay.Hint, width int, pal chromekit.Palette) (content string, geo overlay.Geometry, shift int) {
	blank := dialogBodyLine("", width, pal.FgDim, pal.Canvas)
	if len(body)+3 <= m.askPanelRoom() {
		body = append(slices.Clone(body), blank)
		if !overlay.Raised(pal) {
			body, shift = append([]string{blank}, body...), 1
		}
	}
	content, geo = overlay.Dialog{Width: width, Body: strings.Join(body, "\n"), Hints: hints}.Render(pal)
	return content, geo, shift
}

func (m *OS) accessPanel(body []string, top, n, from, cursor int, hints []overlay.Hint, width int, pal chromekit.Palette) (string, overlay.Geometry, []overlayRowHit) {
	content, geo, shift := m.renderAskPanel(body, hints, width, pal)
	hits := make([]overlayRowHit, 0, n)
	for i := range n {
		y := geo.BodyY + shift + top + i
		hits = append(hits, overlayRowHit{Rect: overlay.Rect{X0: 0, Y0: y, X1: geo.Width, Y1: y + 1}, Idx: from + i, Focus: cursor == from+i})
	}
	return content, geo, hits
}
