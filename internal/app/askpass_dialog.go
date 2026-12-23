package app

import (
	"image/color"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const overlayKindAskpass = "askpass"

const askpassSettle = 500 * time.Millisecond

type askpassState struct {
	open      *session.AttentionItem
	buf       []byte
	openedAt  time.Time
	sent      bool
	hidden    string
	holdPane  string
	holdUntil time.Time
}

const askpassHold = 3 * time.Second

const askpassFrame = 2

// AskpassOpen reports whether the dialog owns the keyboard.
func (m *OS) AskpassOpen() bool { return m.askpass.open != nil }

func (m *OS) askpassFor() *session.AttentionItem {
	w := m.GetFocusedWindow()
	if !m.Inbox.anySecret || m.ShowInbox || w == nil {
		return nil
	}
	for i := range m.Inbox.Items {
		if it := &m.Inbox.Items[i]; it.Secret != nil && it.RequestID != "" && it.Window == w.ID && m.inboxAttached(*it) {
			return it
		}
	}
	return nil
}

func (m *OS) syncAskpass() {
	st := &m.askpass
	front := m.askpassFor()
	if st.open != nil && front != nil && front.ID == st.open.ID {
		return
	}
	if st.hidden != "" && (front == nil || front.RequestID != st.hidden) {
		st.hidden = ""
	}
	clear(st.buf)
	*st = askpassState{buf: st.buf[:0], hidden: st.hidden, holdPane: st.holdPane, holdUntil: st.holdUntil}
	if front == nil || front.RequestID == st.hidden || m.UpgradeConfirmOpen() || m.inboxNonce() == "" {
		return
	}
	if front.Window == st.holdPane && time.Now().Before(st.holdUntil) {
		return
	}
	cp := *front
	st.open, st.openedAt = &cp, time.Now()
}

// AskpassKey handles a key while the dialog is open.
func (m *OS) AskpassKey(msg tea.KeyPressMsg) tea.Cmd {
	st := &m.askpass
	if m.notThePersonsKey() || time.Since(st.openedAt) < askpassSettle {
		return nil
	}
	esc := msg.Code == tea.KeyEscape
	switch {
	case st.sent:
		if esc {
			clear(st.buf)
			*st = askpassState{buf: st.buf[:0], hidden: st.open.RequestID, holdPane: st.holdPane, holdUntil: st.holdUntil}
		}
	case esc:
		st.holdPane, st.holdUntil = st.open.Window, time.Now().Add(askpassHold)
		return m.askpassSend(true)
	case msg.Code == tea.KeyEnter:
		if len(st.buf) > 0 {
			return m.askpassSend(false)
		}
	case msg.Code == tea.KeyBackspace:
		_, n := utf8.DecodeLastRune(st.buf)
		clear(st.buf[len(st.buf)-n:])
		st.buf = st.buf[:len(st.buf)-n]
	case msg.Code == 'u' && msg.Mod == tea.ModCtrl:
		clear(st.buf)
		st.buf = st.buf[:0]
	case msg.Mod&(tea.ModCtrl|tea.ModAlt|tea.ModSuper) == 0:
		m.AskpassPaste(msg.Text)
	}
	return nil
}

// AskpassPaste puts text in the field: printable characters of its first
// line, as a password manager pastes it.
func (m *OS) AskpassPaste(text string) {
	st := &m.askpass
	if st.sent || m.notThePersonsKey() {
		return
	}
	for _, r := range text {
		if r == '\n' || len(st.buf)+utf8.RuneLen(r) > 4096 {
			return
		}
		if r >= 0x20 && r != 0x7f {
			st.buf = utf8.AppendRune(st.buf, r)
		}
	}
}

func (m *OS) askpassSend(cancel bool) tea.Cmd {
	st := &m.askpass
	extra := map[string]any{"cancel": true}
	label := "cancelled"
	if !cancel {
		extra = map[string]any{"secret": append([]byte(nil), st.buf...)}
		label = "answer sent"
	}
	clear(st.buf)
	st.buf, st.sent = st.buf[:0], true
	return m.inboxAnswerAskCmd(*st.open, label, extra)
}

func (m *OS) askpassAnswered(msg InboxAskAnsweredMsg) {
	if st := &m.askpass; st.open != nil && st.sent && (msg.Err != nil || !msg.Applied) {
		st.sent = false
	}
}

func dialogWrapped(body []string, text string, width int, ink, bg color.Color) []string {
	for _, l := range wrapPlain(text, max(width-2, 1)) {
		body = append(body, dialogBodyLine(l, width, ink, bg))
	}
	return body
}

func (m *OS) renderAskpass() (string, overlay.Geometry) {
	st := &m.askpass
	sec := st.open.Secret
	pal := m.overlayUI()
	width := overlay.DialogFitWidth(64, m.modalRoomWidth())
	title, field, shown := "Enter a secret", "Answer:", false
	switch sec.Kind {
	case "confirm":
		title, field, shown = "Answer a question", "Answer (yes or no):", true
	case "username":
		title, field, shown = "Enter a user name", "User name:", true
	case "passphrase":
		title, field = "Unlock a key", "Passphrase:"
	case "password":
		title, field = "Enter a password", "Password:"
	case "pin":
		title, field = "Enter a PIN", "PIN:"
	}
	who := "A program"
	if name, _, _ := strings.Cut(sec.Program, " "); name != "" {
		who = filepath.Base(name)
	}
	body := []string{dialogTitleLine(title, width-2, width, pal.Fg, pal.Canvas), ""}
	body = dialogWrapped(body, who+" in pane "+inboxWho(*st.open)+" asks:", width, pal.FgDim, pal.Canvas)
	for _, l := range strings.Split(sec.Prompt, "\n") {
		body = dialogWrapped(body, "  "+printableTitle(l), width, pal.Fg, pal.Canvas)
	}
	if sec.Program != "" {
		body = dialogWrapped(append(body, ""), "Command: "+printableTitle(sec.Program), width, pal.FgDim, pal.Canvas)
	}
	answer := dialogWrapped([]string{""}, field, width, pal.FgDim, pal.Canvas)
	typed := strings.Repeat("•", utf8.RuneCount(st.buf))
	if shown {
		typed = printableTitle(string(st.buf))
	}
	note := "Check the command before you answer. The answer goes to that program only."
	if st.sent {
		note = "Sending your answer..."
	}
	answer = append(answer, dialogBodyLine(" "+fieldTail(typed, max(width-5, 1))+"▏", width, pal.Fg, pal.Surface))
	foot := dialogWrapped([]string{""}, note, width, pal.FgMute, pal.Canvas)
	if room := m.GetRenderHeight() - askpassFrame; len(body)+len(answer)+len(foot) > room {
		body, answer, foot = withoutEmptyLines(body), withoutEmptyLines(answer), withoutEmptyLines(foot)
		if len(body)+len(answer)+len(foot) > room {
			foot = nil
		}
		body = fitDialogText(body, max(room-len(answer), 1), width, pal)
	}
	body = slices.Concat(body, answer, foot)
	for i, l := range body {
		if l == "" {
			body[i] = dialogBodyLine("", width, pal.FgDim, pal.Canvas)
		}
	}
	hints := []overlay.Hint{{Key: overlay.EnterKey(), Label: "send"}, {Key: "esc", Label: "cancel"}}
	return overlay.Dialog{Title: "Secret", Room: m.askPanelRoom(), Width: width, Body: strings.Join(body, "\n"), Hints: hints}.Render(pal)
}
