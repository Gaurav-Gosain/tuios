package app

import (
	"encoding/json"
	"errors"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/faropen"
	"github.com/Gaurav-Gosain/tuios/internal/openedcopy"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const farOpenAskMax = 8

type farOpenState struct {
	next uint64
	asks map[uint64]farOpenAsk
	jobs map[string]farOpenJob
}

type farOpenAsk struct {
	host, path, name string
	dir              bool
	big              bool
	preview          bool
	line             int
	guard            bool
	typeAsk          bool
	replaceLocal     string
}

type farOpenJob struct {
	ask   farOpenAsk
	place openedcopy.Place
	far   string
}

type farOpenPreparedMsg struct {
	Ask   *farOpenAsk
	Text  string
	Note  string
	Level string
	Open  string
	Host  string
	Row   *session.TransferRow
	Job   farOpenJob
}

type farOpenEndedMsg struct {
	Open string
	Host string
	Note string
}

func (m *OS) farOpenHost() (host string, ok bool) {
	switch {
	case m.filesView.Host != "" && m.AttachedHost != "":
		return "", false
	case m.filesView.Host != "":
		return m.filesView.Host, true
	}
	return m.AttachedHost, true
}

func (m *OS) offerFarOpen(ask farOpenAsk, text string) {
	st := &m.farOpen
	if st.asks == nil {
		st.asks = map[uint64]farOpenAsk{}
	}
	st.next++
	id := st.next
	st.asks[id] = ask
	delete(st.asks, id-farOpenAskMax)
	m.ShowNotificationFrom(text, "info", m.Settings.NotificationWarningDuration, NotifTarget{FarOpen: id})
}

func (m *OS) farOpenOfferText(ask farOpenAsk) string {
	return printableTitle(ask.name) + " is on " + sanitizeLinkText(ask.host) +
		". Click to open a " + m.farCopyWord() + " here."
}

func (m *OS) farCopyWord() string { return faropen.CopyWord(m.filesRules()) }

func isFarOpenAsk(t *NotifTarget) bool { return t != nil && t.FarOpen != 0 }

// FarOpenOfferAt reports whether x, y is on the body of the dock message,
// and that message is an offer to open a copy.
func (m *OS) FarOpenOfferAt(x, y int) bool {
	z := m.notifHit
	if !z.Active || len(m.Notifications) == 0 || y != z.Y || x < z.X0 || x >= z.DismissX0 {
		return false
	}
	top := m.Notifications[len(m.Notifications)-1]
	return isFarOpenAsk(top.Target) && sameDrawnNotification(top, z.Drawn)
}

func (m *OS) acceptFarOpen(id uint64) {
	ask, ok := m.farOpen.asks[id]
	if !ok {
		m.ShowNotification("That offer ended. Click the file again.", "info", m.Settings.NotificationDuration)
		return
	}
	delete(m.farOpen.asks, id)
	if ask.typeAsk {
		if m.openTypesOK == nil {
			m.openTypesOK = map[string]bool{}
		}
		m.openTypesOK[faropen.TypeOf(ask.name)] = true
		ask.typeAsk = false
	}
	m.runFarAsk(ask)
}

func (m *OS) runFarAsk(ask farOpenAsk) {
	switch {
	case ask.preview:
		m.queueSidebarCmd(m.OpenQuickLookPathOn(ask.host, ask.path, ask.line, false))
		return
	case ask.host == "":
		rules := m.filesRules()
		p := ask.path
		m.queueSidebarCmd(func() tea.Msg { return startFileOpener(p, rules) })
		return
	}
	for _, job := range m.farOpen.jobs {
		if job.ask.host == ask.host && job.ask.path == ask.path {
			m.ShowNotification("The copy of "+printableTitle(ask.name)+" has not ended yet. It opens when it ends.", "info", m.Settings.NotificationDuration)
			return
		}
	}
	var files config.FilesConfig
	if m.UserConfig != nil {
		files = m.UserConfig.Files
	}
	onHost := m.verbOnHostCaller()
	call := m.transferCaller()
	hint := m.farSendHint()
	m.queueSidebarCmd(func() tea.Msg { return prepareFarOpen(ask, files, hint, onHost, call) })
}

type farStat struct {
	Exists bool             `json:"exists"`
	Info   session.FileInfo `json:"info"`
}

func (a farOpenAsk) shared() faropen.Ask {
	return faropen.Ask{Host: a.host, Path: a.path, Name: a.name, Dir: a.dir, Big: a.big, Guard: a.guard, ReplaceLocal: a.replaceLocal}
}

func (a farOpenAsk) with(s faropen.Ask) farOpenAsk {
	a.dir, a.big, a.replaceLocal = s.Dir, s.Big, s.ReplaceLocal
	return a
}

func prepareFarOpen(ask farOpenAsk, files config.FilesConfig, hint string, onHost func(string, string, map[string]any) (json.RawMessage, error), call inboxVerbCall) farOpenPreparedMsg {
	p := faropen.Prepare(ask.shared(), files, hint, onHost, faropen.Call(call))
	msg := farOpenPreparedMsg{Text: p.Text, Note: p.Note, Level: p.Level, Open: p.Open, Row: p.Row}
	switch {
	case p.Ask != nil:
		again := ask.with(*p.Ask)
		msg.Ask = &again
	case p.Open != "":
		msg.Host = ask.host
	case p.Row != nil:
		msg.Job = farOpenJob{ask: ask.with(p.Job.Ask), place: p.Job.Place, far: p.Job.Far}
	}
	return msg
}

func (m *OS) farSendHint() string {
	if m.KeybindRegistry != nil {
		if keys := m.KeybindRegistry.Keys(config.TableSidebarFiles, "file_send"); len(keys) > 0 {
			return " Press " + keys[0] + " to send it to a folder here."
		}
	}
	return ""
}

func verbErrText(err error) string {
	var verr *session.VerbCallError
	if errors.As(err, &verr) && verr.Message != "" {
		return printableTitle(verr.Message)
	}
	return printableTitle(err.Error())
}

func (m *OS) handleFarOpenPrepared(msg farOpenPreparedMsg) tea.Cmd {
	switch {
	case msg.Ask != nil:
		m.offerFarOpen(*msg.Ask, msg.Text)
	case msg.Open != "":
		if msg.Note != "" {
			m.ShowNotification(msg.Note, "warning", m.Settings.NotificationWarningDuration)
		}
		return m.openFarCopy(msg.Open, msg.Host)
	case msg.Row != nil:
		st := &m.farOpen
		if st.jobs == nil {
			st.jobs = map[string]farOpenJob{}
		}
		st.jobs[msg.Row.ID] = msg.Job
		m.ShowNotification("Copying "+printableTitle(msg.Job.ask.name)+" from "+sanitizeLinkText(msg.Job.ask.host)+
			". It opens as a "+m.farCopyWord()+" when the copy ends.", "info", m.Settings.NotificationDuration)
		if i := m.transferRowIndex(msg.Row.ID); i >= 0 && transferEnded(m.transfers.rows[i].State) {
			cmd, _ := m.farOpenCopyEnded(m.transfers.rows[i])
			return cmd
		}
		cmd := m.applyTransferRow(*msg.Row, false)
		m.transfersChanged()
		return batchCmds(cmd, m.transfersLingerCmd())
	default:
		m.ShowNotification(msg.Note, msg.Level, m.Settings.NotificationDuration)
	}
	return nil
}

func (m *OS) farOpenCopyEnded(row session.TransferRow) (tea.Cmd, bool) {
	job, ok := m.farOpen.jobs[row.ID]
	if !ok {
		return nil, false
	}
	delete(m.farOpen.jobs, row.ID)
	switch row.State {
	case "done":
	case "failed":
		m.ShowNotification(transferFailedText(row)+" Nothing was opened.", "error", m.Settings.NotificationDuration*2)
		return nil, true
	default:
		return nil, true
	}
	readOnly := m.filesRules().RemoteReadOnly()
	return func() tea.Msg {
		path, note := faropen.Finish(faropen.Job{Ask: job.ask.shared(), Place: job.place, Far: job.far}, readOnly)
		return farOpenEndedMsg{Open: path, Host: job.ask.host, Note: note}
	}, true
}

func (m *OS) handleFarOpenEnded(msg farOpenEndedMsg) tea.Cmd {
	if msg.Open == "" {
		m.ShowNotification(msg.Note, "warning", m.Settings.NotificationDuration)
		return nil
	}
	return m.openFarCopy(msg.Open, msg.Host)
}

func (m *OS) openFarCopy(p, host string) tea.Cmd {
	rules := m.filesRules()
	return func() tea.Msg {
		msg := startFileOpener(p, rules)
		msg.Copy, msg.Host, msg.ReadOnly = true, host, rules.RemoteReadOnly()
		return msg
	}
}
