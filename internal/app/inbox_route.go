package app

import (
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func (m *OS) inboxDialer() inboxDial { return m.attachedDialer() }

func (m *OS) inboxActCaller() inboxVerbCall {
	if m.AttachedHost == "" {
		return m.machineCaller(m.attachedMachine())
	}
	return asksForAccess(m.machineCaller(m.attachedMachine()))
}

func (m *OS) inboxCanAct(what string) bool {
	if m.DaemonClient != nil || m.Inbox.call != nil {
		return true
	}
	m.ShowNotification(what+" needs a client attached to a daemon", "warning", m.Settings.NotificationDuration)
	return false
}

// InboxRewatchMsg starts the Inbox watch again, on the daemon the client is
// now attached to.
type InboxRewatchMsg struct{}

func (m *OS) restartInboxWatch() tea.Cmd {
	m.closePersonLinks()
	ck := &m.Inbox.ck
	ck.farCards, ck.dispatch, ck.dispatchBoard, ck.dispatchBusy, ck.card = nil, nil, "", false, nil
	ck.dispatchSteps, ck.dispatchThen = 0, ""
	ck.cardsGen++
	var board tea.Cmd
	if ck.board {
		board = batchCmds(m.cockpitFarCardsCmd(), m.cockpitDispatchCmd())
	}
	if m.inboxEvents == nil {
		ck.cards = nil
		return batchCmds(m.startInboxWatch(), board)
	}
	m.endInboxWatch()
	m.inboxEvents = nil
	m.Inbox.Items = nil
	ck.cards = nil
	m.Inbox.Live = false
	m.MarkAllDirty()
	return batchCmds(m.startInboxWatch(), board)
}

func inboxActErr(err error, host string) string {
	if e, ok := errors.AsType[*machineAccessErr](err); ok && host != "" {
		return machineAccessText(e, host)
	}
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
