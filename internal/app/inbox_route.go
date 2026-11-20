package app

import (
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func (m *OS) inboxDialer() inboxDial { return m.attachedDialer() }

func (m *OS) inboxActCaller() inboxVerbCall { return m.machineCaller(m.attachedMachine()) }

func (m *OS) inboxCanAct(what string) bool {
	if m.DaemonClient != nil || m.Inbox.call != nil {
		return true
	}
	m.ShowNotification(what+" needs a client attached to a daemon", "warning", m.Settings.NotificationDuration)
	return false
}

func (m *OS) inboxElsewhere(it session.AttentionItem, what string) bool {
	if it.Host == "" {
		return false
	}
	m.ShowNotification(what+" is not sent: this item is on "+printableTitle(it.Host)+". Attach there to act on it", "warning", m.Settings.NotificationDuration)
	return true
}

// InboxRewatchMsg starts the Inbox watch again, on the daemon the client is
// now attached to.
type InboxRewatchMsg struct{}

func (m *OS) restartInboxWatch() tea.Cmd {
	ck := &m.Inbox.ck
	ck.farCards, ck.dispatch, ck.dispatchBoard, ck.dispatchBusy, ck.card = nil, nil, "", false, nil
	ck.cardsGen++
	var board tea.Cmd
	if ck.board {
		board = tea.Batch(m.cockpitFarCardsCmd(), m.cockpitDispatchCmd())
	}
	if m.inboxEvents == nil {
		ck.cards = nil
		return tea.Batch(m.startInboxWatch(), board)
	}
	m.endInboxWatch()
	m.inboxEvents = nil
	m.Inbox.Items = nil
	ck.cards = nil
	m.Inbox.Live = false
	m.MarkAllDirty()
	return tea.Batch(m.startInboxWatch(), board)
}

func inboxActErr(err error, host string) string {
	ce, ok := errors.AsType[*session.VerbCallError](err)
	if !ok || ce.Code != session.ErrVerbForbidden || ce.Hint == nil || len(ce.Hint.Missing) == 0 || host == "" {
		return err.Error()
	}
	quoted := make([]string, 0, len(ce.Hint.Missing))
	for _, c := range ce.Hint.Missing {
		quoted = append(quoted, `"`+c+`"`)
	}
	grants := strings.Join(quoted, ", ")
	where := printableTitle(host)
	text := "it needs " + grants + " on " + where + "."
	if ce.Hint.Table != "" {
		text += " Add " + grants + " to allow in " + ce.Hint.Table + " in the config on " + where + "."
	}
	return text
}
