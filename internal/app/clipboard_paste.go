package app

import (
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
)

const hostPasteTimeout = 2 * time.Second

// PasteTimeoutMsg fires when a clipboard query has gone unanswered for
// hostPasteTimeout. Seq names the request it belongs to, so a reply that already
// landed makes it a no-op.
type PasteTimeoutMsg struct {
	Seq uint64
}

// BrowserPasteKeys is what the browser in front of a tuios-web session does
// with the paste keys. The page decides it, and tuios-web tells the session.
type BrowserPasteKeys struct {
	// Apple is a Mac or an iOS device, where Cmd+V pastes.
	Apple bool
	// CtrlVToProgram is set when tuios-web runs with --ctrl-v-to-program,
	// so plain Ctrl+V reaches the pane and does not paste.
	CtrlVToProgram bool
}

func (k BrowserPasteKeys) keys() string {
	switch {
	case k.Apple:
		return "cmd+v"
	case k.CtrlVToProgram:
		return "ctrl+shift+v or shift+insert"
	default:
		return "ctrl+v, ctrl+shift+v or shift+insert"
	}
}

// ClipboardReadUnsupportedReason explains why tuios cannot read the clipboard
// here, or "" when it can. It says what to do instead.
//
// A browser tab is the one client where the answer is known in advance. The
// terminal in the page never replies to the OSC 52 read query, because reading
// the clipboard is a permission the browser grants to a user gesture and not to
// a program on the far end of a socket. The browser's own paste is a real user
// gesture, so it works, and it arrives here as a bracketed paste.
//
// The page keeps the paste keys for the browser, so they do not reach tuios
// in a browser. This note is for the pane menu's Paste row and a paste key
// the user bound to some other chord.
func (m *OS) ClipboardReadUnsupportedReason() string {
	if !m.BrowserClient {
		return ""
	}
	return "The browser does not give the clipboard to tuios. Press " + m.BrowserPaste.keys() + " to paste."
}

// RequestHostPaste asks the terminal for its clipboard, or says why it cannot.
// It is the one way in: the paste key and the pane menu's Paste row both call
// it, so neither can offer a paste the other has already found impossible.
func (m *OS) RequestHostPaste() tea.Cmd {
	at := m.inputTarget()
	if m.keyTarget != nil {
		at = *m.keyTarget
	}
	return m.requestHostPaste(at)
}

type pasteRequest struct {
	seq     uint64
	asked   time.Time
	dialog  dialogID
	target  inputTarget
	pending bool
}

type NativePasteMsg struct {
	Seq     uint64
	Content string
}

func (m *OS) requestHostPaste(at inputTarget) tea.Cmd {
	if reason := m.ClipboardReadUnsupportedReason(); reason != "" {
		m.ShowNotification(reason, "warning", m.Settings.NotificationDuration)
		return nil
	}
	now := time.Now()
	m.pastes = slices.DeleteFunc(m.pastes, func(q pasteRequest) bool { return now.Sub(q.asked) > hostPasteReplyWindow })
	m.pasteSeq++
	seq := m.pasteSeq
	m.pastes = append(m.pastes, pasteRequest{seq: seq, asked: now, dialog: m.dialogNow().question(), target: at, pending: true})

	if m.nativeClipboardAllowed() {
		if tool := DetectClipboardTool(); tool != nil {
			return batchCmds(
				func() tea.Msg {
					text, err := tool.Read()
					if err != nil {
						return PasteTimeoutMsg{Seq: seq}
					}
					return NativePasteMsg{Seq: seq, Content: text}
				},
				m.tickUntilStop(hostPasteTimeout, func(time.Time) tea.Msg { return PasteTimeoutMsg{Seq: seq} }),
			)
		}
	}

	return batchCmds(
		tea.ReadClipboard,
		m.tickUntilStop(hostPasteTimeout, func(time.Time) tea.Msg { return PasteTimeoutMsg{Seq: seq} }),
	)
}

const hostPasteReplyWindow = time.Minute

func (m *OS) pastePending() bool {
	return slices.ContainsFunc(m.pastes, func(q pasteRequest) bool { return q.pending })
}

// ClaimPasteReply reports whether a clipboard reply answers a query tuios
// sent, and uses that query up, so one query pastes at most once.
//
// A reply that answers nothing must not be pasted. The host terminal sends a
// clipboard reply to whoever asked, and tuios is not the only one who can ask:
// a pane can print its own OSC 52 query, or a sequence that makes the terminal
// answer one, and the reply then arrives here as if the user had pressed the
// paste key. Typed into the focused pane, it would run.
//
// A reply also answers nothing when another dialog is on top now than when
// tuios asked, or when that dialog closed.
//
// An empty terminal reply does not use the query up. It pastes nothing, and some
// terminals answer at once with an empty clipboard before the real answer
// arrives.
func (m *OS) ClaimPasteReply(content string, seq uint64) bool {
	m.pasteTarget = nil
	for i, q := range m.pastes {
		if seq != 0 && q.seq != seq {
			continue
		}
		if content != "" || seq != 0 {
			m.pastes = slices.Delete(m.pastes, i, i+1)
		} else {
			m.pastes[i].pending = false
		}
		if time.Since(q.asked) > hostPasteReplyWindow || q.dialog != m.dialogNow().question() {
			return false
		}
		m.pasteTarget = &q.target
		return true
	}
	return false
}

func (m *OS) pasteTimedOut(msg PasteTimeoutMsg) bool {
	for i, q := range m.pastes {
		if q.seq == msg.Seq && q.pending {
			m.pastes[i].pending = false
			return true
		}
	}
	return false
}
