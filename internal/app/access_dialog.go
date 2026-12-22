package app

import (
	"image/color"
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
)

const (
	overlayKindAccess = "access"

	accessDialogWidth = 66
	accessLabelWidth  = 16
	accessListRows    = 8
	accessNoticeWide  = 120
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
	st.open, st.list, st.item, st.selected, st.sent = true, fromList, it, 0, false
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
	case i >= 0 && (asks[i].Summary != st.item.Summary || !slices.Equal(asks[i].Options, st.item.Options)):
		m.showAccessItem(asks[i], st.list)
	case i >= 0:
		st.item = asks[i]
	case st.list && len(asks) > 0:
		m.showAccessList()
	default:
		m.CloseAccess()
	}
}

func (m *OS) clearAccessNotice() bool {
	n := len(m.Notifications)
	m.Notifications = slices.DeleteFunc(m.Notifications, func(n Notification) bool { return isAccessNotice(n.Target) })
	return len(m.Notifications) != n
}

func accessQuestion(it session.AttentionItem) string {
	who := inboxWho(it)
	if it.Access.Machine == "" {
		who = "“" + who + "”"
	}
	return "Let " + who + " " + printableTitle(it.Access.Wants) + "?"
}

func (m *OS) accessNoticeText(asks []session.AttentionItem) string {
	key := m.accessKeyText()
	if m.GetRenderWidth() < accessNoticeWide && key != "" {
		if len(asks) > 1 {
			return strconv.Itoa(len(asks)) + " requests for access. " + key
		}
		return overlay.Truncate(inboxWho(asks[0]), 10) + " asks for access. " + key
	}
	if len(asks) > 1 {
		if key == "" {
			return strconv.Itoa(len(asks)) + " requests for access wait in the Inbox."
		}
		return strconv.Itoa(len(asks)) + " requests for access. " + key + " opens them."
	}
	tail := " " + key + " opens it."
	if key == "" {
		tail = " Click to open it."
	}
	text := accessQuestion(asks[0]) + tail
	if lipgloss.Width(text) > config.NotificationMaxWidth-notifChromeWidth {
		text = "“" + overlay.Truncate(inboxWho(asks[0]), 24) + "” asks for access." + tail
	}
	return text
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
// answers, Esc closes with no answer, and any other key goes back to the
// first answer, which gives nothing.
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
		st.selected = min(st.selected+1, n-1)
	case "up":
		st.selected = max(st.selected-1, 0)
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
	m.access.selected = idx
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
	cmd := m.inboxAnswerAskCmd(st.item, st.item.Options[idx], map[string]any{"upgrade_dialog": true})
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

	body := []string{dialogTitleLine(printableTitle(it.Summary), inner, width, pal.Fg, bg)}
	gap := func() { body = append(body, dialogBodyLine("", width, pal.FgDim, bg)) }
	text := func(s string, ink color.Color) {
		for _, l := range wrapPlain(s, inner) {
			body = append(body, dialogBodyLine(l, width, ink, bg))
		}
	}
	row := func(label, value string) {
		for i, l := range wrapPlain(value, max(inner-accessLabelWidth, 8)) {
			if i > 0 {
				label = ""
			}
			body = append(body, chromekit.Fill(overlay.Style(bg).Render(" ")+
				overlay.Style(bg).Foreground(pal.FgMute).Render(label+strings.Repeat(" ", max(accessLabelWidth-lipgloss.Width(label), 0)))+
				overlay.Style(bg).Foreground(pal.Fg).Render(l), width, bg))
		}
	}
	gap()
	if it.Access.Machine != "" {
		row("Machine", printableTitle(it.Access.Machine))
	} else {
		row("Agent", inboxWho(it))
		row("Session", printableTitle(m.sessionTitle(it.Session)))
	}
	if it.Access.Reason != "" {
		row("The agent says", "“"+printableTitle(it.Access.Reason)+"”")
	}
	gap()
	for _, l := range it.Access.Meaning {
		text(printableTitle(l), pal.FgDim)
	}
	if it.Access.Warning != "" {
		text(printableTitle(it.Access.Warning), pal.Warn)
	}
	note := "You can change this later in Settings, Daemon, Access."
	if st.sent {
		note = "Sending your answer..."
	}
	if st.sent || m.askPanelRoom() >= accessNoteRows {
		gap()
		body = append(body, dialogBodyLine(note, width, pal.FgMute, bg))
	}
	labels := make([]string, len(it.Options))
	for i, o := range it.Options {
		labels[i] = printableTitle(o)
	}
	esc := "answer later"
	if st.list && len(m.accessAsks()) > 1 {
		esc = "back"
	}
	return m.accessPanel(body, labels, 0, st.selected, []overlay.Hint{{Key: overlay.EnterKey(), Label: "choose"}, {Key: "esc", Label: esc}}, width, pal)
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
	return m.accessPanel(body, labels, from, st.listNav.Cursor, []overlay.Hint{{Key: overlay.EnterKey(), Label: "open"}, {Key: "esc", Label: "answer later"}}, width, pal)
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

func (m *OS) accessPanel(body, labels []string, from, cursor int, hints []overlay.Hint, width int, pal chromekit.Palette) (string, overlay.Geometry, []overlayRowHit) {
	bg := pal.Canvas
	body = append(body, chromekit.Fill(overlay.Style(bg).Render(" ")+overlay.DashRule(max(width-2, 0), bg, pal), width, bg))
	top := len(body)
	for i, label := range labels {
		body = append(body, dialogAnswerRow(label, cursor == from+i, false, width, pal))
	}
	content, geo, shift := m.renderAskPanel(body, hints, width, pal)
	hits := make([]overlayRowHit, 0, len(labels))
	for i := range labels {
		y := geo.BodyY + shift + top + i
		hits = append(hits, overlayRowHit{Rect: overlay.Rect{X0: 0, Y0: y, X1: geo.Width, Y1: y + 1}, Idx: from + i, Focus: cursor == from+i})
	}
	return content, geo, hits
}
