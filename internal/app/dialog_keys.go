package app

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

const (
	dialogQuiet      = 500 * time.Millisecond
	dialogRepeat     = 80 * time.Millisecond
	dialogAnswerWait = 20 * time.Second
	dialogKeyEnter   = "enter"
	dialogKeyEscape  = "esc"
	dialogClick      = "click"

	dialogKindPrompt       = "prompt"
	dialogKindRename       = "rename"
	dialogKindQuit         = "quit"
	dialogKindSessionClose = "sessionclose"
	dialogKindFile         = "filedialog"
	dialogKindWorktree     = "worktreeprompt"
)

var dialogClock = time.Now

type dialogID struct {
	kind, id string
	step     int
	armed    bool
	field    bool
	sent     bool
	loading  bool
}

func (id dialogID) question() dialogID {
	id.armed, id.sent = false, false
	return id
}

type dialogKeys struct {
	now       dialogID
	seen      []dialogID
	known     bool
	ready     bool
	quietFrom time.Time
	sentAt    time.Time
	last      string
	lastAt    time.Time
	used      string
	usedUntil time.Time
	ticking   bool
	own       bool
	opener    string
	presses   int
	openedAt  int
	asked     int
	clickX    int
	clickY    int
}

type dialogQuietMsg struct{}

func (m *OS) dialogNow() dialogID {
	switch {
	case m.UpgradeConfirmOpen():
		return dialogID{kind: overlayKindUpgradeConfirm, id: m.upgradeConfirm.open.ID, sent: m.upgradeConfirm.sent}
	case m.WorktreeUnlockOpen():
		u := &m.worktreeUnlock
		return dialogID{kind: overlayKindWorktreeUnlock, id: u.session, armed: u.second, sent: u.sent}
	case m.AskpassOpen():
		return dialogID{kind: overlayKindAskpass, id: m.askpass.open.ID, sent: m.askpass.sent}
	case m.AccessOpen():
		if m.access.item.ID == "" {
			return dialogID{kind: overlayKindAccess}
		}
		return dialogID{kind: overlayKindAccess, id: m.access.item.ID, step: m.access.asked, sent: m.access.sent}
	case m.TaskCaptureOpen(), m.MachineSheetOpen():
		return dialogID{}
	case m.PromptOpen():
		return dialogID{kind: dialogKindPrompt, id: m.prompt.req.ID}
	case m.JumpAskOnTop():
		return m.jumpDialogID()
	case m.ShowSessionClose:
		return dialogID{kind: dialogKindSessionClose, id: m.SessionCloseTarget + "\x00" + m.SessionCloseWindow, step: m.SessionCloseWorkspace}
	case m.DaemonRestartOpen():
		return dialogID{kind: overlayKindRestart, id: strconv.Itoa(m.restart.gen), step: int(m.restart.phase), sent: m.restart.running(), loading: m.restart.phase == restartReading}
	case m.UpgradeOfferOpen():
		return dialogID{kind: overlayKindUpgradeOffer, id: strconv.Itoa(m.upgradeOffer.gen), step: int(m.upgradeOffer.phase), loading: m.upgradeOffer.phase == offerChecking}
	case m.HintsOpen(), m.PaneLabelsOpen():
		return dialogID{}
	case m.ShowQuitMenu:
		return dialogID{kind: dialogKindQuit}
	case m.ContextMenuActive(), m.PathPickerOpen(), m.Menu != "" && m.menuOrigin.Set, m.ReviewOpen(), m.ShowAccentPicker:
		return dialogID{}
	case m.Renaming():
		return dialogID{kind: dialogKindRename, field: true}
	case m.FilePromptOpen():
		p := &m.filePrompt
		return dialogID{kind: dialogKindFile, id: cmp.Or(p.Target, strings.Join(p.Paths, "\x00")), step: int(p.Kind), field: m.filePromptTyping()}
	case m.WorktreePromptOpen():
		return dialogID{kind: dialogKindWorktree, field: true}
	case m.PluginApprovalOpen():
		p := &m.pluginApproval
		return dialogID{kind: overlayKindPluginApproval, id: pluginAskKey(*p.open), armed: p.denyArmed, sent: p.busy}
	case m.EnvApprovalOpen():
		e := &m.envApproval
		return dialogID{kind: overlayKindEnvApproval, id: e.open.Path + "\x00" + e.open.Hash, sent: e.busy}
	case m.IntegrationAskOpen():
		return dialogID{kind: overlayKindIntegrationAsk, id: m.integrationAsk.st.Harness, step: int(m.integrationAsk.verb)}
	case m.SimpleAskOpen():
		return dialogID{kind: overlayKindSimpleAsk}
	case m.JumpAskOpen():
		return m.jumpDialogID()
	case m.CopyDialogOpen():
		d := m.transfers.dialog
		id := dialogID{kind: overlayKindCopyDialog, id: d.row.ID, step: int(d.kind), field: d.kind == copyDialogSendDir, sent: d.sent}
		if len(d.row.Conflicts) > 0 {
			id.id += "\x00" + d.row.Conflicts[0].Rel
		}
		return id
	}
	return dialogID{}
}

func (m *OS) jumpDialogID() dialogID {
	return dialogID{kind: overlayKindJumpAsk, step: int(m.jumpAskGen), sent: m.jumpAsk.busy}
}

func (m *OS) dropDialog() {
	switch m.dialogKeys.now.kind {
	case overlayKindUpgradeConfirm:
		m.upgradeConfirm = upgradeConfirmState{hidden: m.upgradeConfirm.open.RequestID}
	case overlayKindWorktreeUnlock:
		m.closeWorktreeUnlock()
	case overlayKindAskpass:
		m.hideAskpass()
	case overlayKindAccess:
		m.CloseAccess()
	case overlayKindPluginApproval:
		m.ClosePluginApproval()
	case overlayKindEnvApproval:
		m.CloseEnvApproval()
	case overlayKindJumpAsk:
		m.CloseJumpAsk()
	case overlayKindCopyDialog:
		m.CloseCopyDialog()
	}
}

func (m *OS) noteDialog() {
	d := &m.dialogKeys
	id, asked := m.dialogNow(), d.asked
	d.asked = 0
	if id == d.now {
		return
	}
	at, was := dialogClock(), d.now
	d.now, d.sentAt = id, at
	if was.sent && d.used != "" {
		d.usedUntil = at.Add(dialogQuiet)
	}
	if id.kind == "" {
		d.seen = d.seen[:0]
		return
	}
	question := id.question()
	if !was.sent && was.armed && !id.armed && was.question() == question {
		return
	}
	seen := slices.Contains(d.seen, question)
	d.ready, d.quietFrom, d.known = false, at, seen && question != was.question()
	if !seen {
		d.seen = append(d.seen, question)
	}
	loaded := d.own && was.loading && was.kind == id.kind && d.openedAt == d.presses
	d.own = false
	if loaded || !opensByItself(id.kind) && asked == d.presses && asked > 0 {
		d.own = true
		if !loaded {
			d.opener, d.openedAt = d.last, d.presses
		}
	}
}

func (m *OS) noteOwnDialog() {
	d := &m.dialogKeys
	before := d.now
	m.noteDialog()
	if before == d.now || d.now.kind == "" || d.known || opensByItself(before.kind) || opensByItself(d.now.kind) || d.now.kind == overlayKindSimpleAsk {
		return
	}
	d.own, d.opener, d.openedAt = true, d.last, d.presses
}

func opensByItself(kind string) bool {
	switch kind {
	case overlayKindUpgradeConfirm, overlayKindAskpass, overlayKindAccess, dialogKindPrompt, overlayKindPluginApproval, overlayKindEnvApproval, overlayKindJumpAsk:
		return true
	}
	return false
}

func (m *OS) dialogWaits() bool {
	d := &m.dialogKeys
	return d.now.kind != "" && !d.now.sent && !d.ready && !d.own && dialogClock().Sub(d.quietFrom) < dialogQuiet
}

func (m *OS) dialogUI(kind string) chromekit.Palette {
	pal := m.overlayUI()
	now := m.dialogKeys.now
	pal.Wait = now.kind == kind && !now.field && m.dialogWaits()
	return pal
}

func (m *OS) dialogQuietCmd() tea.Cmd {
	d := &m.dialogKeys
	if d.ticking || !m.dialogWaits() {
		return nil
	}
	d.ticking = true
	return tea.Tick(dialogQuiet-dialogClock().Sub(d.quietFrom), func(time.Time) tea.Msg { return dialogQuietMsg{} })
}

// DialogHolds reports whether the dialog on top takes no answer now: it just
// opened, or its answer is on its way.
func (m *OS) DialogHolds() bool {
	return m.dialogKeys.now.sent || m.dialogWaits()
}

// DialogSent reports whether the dialog on top waits for the reply to its
// answer.
func (m *OS) DialogSent() bool { return m.dialogKeys.now.sent }

// DialogTakesKey reports whether key may go on to the dialog on top, or to the
// screen when no dialog is open. held says that the host marked key as the
// repeat of a key that is down. It decides for every dialog, so no dialog
// looks at the time or at its own answer:
//
//   - A dialog that opened by itself, or that asks something else by itself,
//     takes no key until the keyboard was quiet for half a second. Each key
//     starts that time again. A field takes text at once, and only Enter and
//     Escape wait.
//   - A dialog that the last key or click of the person opened takes each other
//     key at once. Only that same key waits. When the dialog needed a reply
//     first and a key came before it, the dialog opened by itself.
//   - A key that repeats does not answer and does not close.
//   - A dialog whose answer is on its way takes no key. When no reply comes for
//     a long time, Escape closes it.
//   - The key that closed a dialog does not go to the pane for half a second,
//     or until another key is pressed. Escape still closes what is open below,
//     and a letter is kept only while it repeats.
//
// A key from a script or from another machine is kept only from a dialog whose
// answer is on its way.
func (m *OS) DialogTakesKey(key string, held bool) bool {
	m.noteDialog()
	d := &m.dialogKeys
	at := dialogClock()
	script := m.ProcessingRemoteKeys || m.pressingTapeKeys
	repeat := false
	if !script {
		repeat = held || key == d.last && at.Sub(d.lastAt) < dialogRepeat
		d.last, d.lastAt = key, at
		d.presses++
	}
	switch {
	case d.now.sent:
		if key == dialogKeyEscape && !script && !repeat && at.Sub(d.sentAt) >= dialogAnswerWait {
			m.dropDialog()
			m.DialogKeyDone(key)
		}
		return false
	case script:
		return true
	case !m.usedKeyPasses(key, repeat, at):
		return false
	case d.now.kind == "":
		return true
	case m.dialogWaits():
		return m.waitingDialogTakes(key, held, repeat, at)
	case d.own && !d.ready && key == d.opener && at.Sub(d.quietFrom) < dialogQuiet:
		return m.waitingDialogTakes(key, held, repeat, at)
	}
	d.ready = true
	return !repeat || m.dialogKeyMayRepeat(key)
}

func (m *OS) usedKeyPasses(key string, repeat bool, at time.Time) bool {
	d := &m.dialogKeys
	switch {
	case d.used == "":
		return true
	case key != d.used:
		d.used = ""
		return true
	case repeat:
		d.usedUntil = at.Add(dialogQuiet)
		return false
	case at.Before(d.usedUntil) && utf8.RuneCountInString(key) > 1:
		return key == dialogKeyEscape && m.OverlayOwnsKeyboard() && !m.SidebarSessionFocused()
	}
	d.used = ""
	return true
}

func (m *OS) waitingDialogTakes(key string, held, repeat bool, at time.Time) bool {
	d := &m.dialogKeys
	d.quietFrom = at
	switch {
	case held, repeat && !d.now.field:
		return false
	case key == dialogKeyEscape:
		return d.known && !repeat
	}
	if d.now.field && key != dialogKeyEnter && key != "ctrl+c" {
		d.ready = true
	}
	return d.ready
}

func (m *OS) dialogKeyMayRepeat(key string) bool {
	switch key {
	case dialogKeyEnter, dialogKeyEscape, "ctrl+c":
		return false
	case "up", "down", "left", "right", "pgup", "pgdown", "home", "end", "backspace":
		return true
	case "tab", "shift+tab":
		return m.dialogKeys.now.kind != overlayKindAccess
	}
	switch m.dialogKeys.now.kind {
	case dialogKindPrompt, overlayKindAskpass, overlayKindPluginApproval:
		return true
	}
	_, move := listDelta(m.ListKeys, key, 1)
	return move || m.dialogKeys.now.field
}

// DialogKeyDone records what key did to the dialog that took it.
func (m *OS) DialogKeyDone(key string) {
	d := &m.dialogKeys
	before := d.now
	if m.ProcessingRemoteKeys || m.pressingTapeKeys {
		m.noteDialog()
		return
	}
	m.noteOwnDialog()
	if before.kind == "" || before == d.now {
		return
	}
	if key == dialogKeyEnter || key == dialogKeyEscape || d.now.sent || before.question() != d.now.question() {
		d.used, d.usedUntil = key, dialogClock().Add(dialogQuiet)
	}
}

// DialogTakesClick reports whether a click at (x, y) may go on to the dialog on
// top, or to what is behind it. A dialog that DialogTakesKey keeps the keys from
// takes no click, and nothing behind it does. When no reply comes for a long
// time, a click outside a dialog closes it.
func (m *OS) DialogTakesClick(x, y int) bool {
	m.noteDialog()
	d := &m.dialogKeys
	hit, over := m.overlayHitAt(x, y)
	twice := d.last == dialogClick && y == d.clickY && max(x-d.clickX, d.clickX-x) <= 1
	d.last, d.clickX, d.clickY = dialogClick, x, y
	d.presses++
	if d.now.kind == "" || over && hit.Kind == overlayKindShot {
		return true
	}
	if d.now.sent {
		if (!over || hit.Kind != d.now.kind) && dialogClock().Sub(d.sentAt) >= dialogAnswerWait {
			d.used = ""
			m.dropDialog()
			m.noteDialog()
		}
		return false
	}
	if m.dialogWaits() || d.own && !d.ready && twice && d.opener == dialogClick && dialogClock().Sub(d.quietFrom) < dialogQuiet {
		return false
	}
	d.ready, d.used = true, ""
	return true
}

// DialogClickDone records what a click, or its release, opened.
func (m *OS) DialogClickDone() { m.noteOwnDialog() }

// SettleDialogForTest makes the dialog on top take answers, as if it was open
// for a while. Tests use it. Production code never calls it.
func (m *OS) SettleDialogForTest() {
	m.noteDialog()
	m.dialogKeys.ready, m.dialogKeys.last = true, ""
}

func waitingText(text []string, note string, width int, pal chromekit.Palette) []string {
	out := slices.Clone(text)
	for i := range out {
		switch i {
		case 0:
		case 1:
			out[i] = dialogBodyLine(note, width, pal.FgMute, pal.Canvas)
		default:
			out[i] = dialogBodyLine("", width, pal.FgMute, pal.Canvas)
		}
	}
	return out
}

func fieldCaret(pal chromekit.Palette) string {
	if pal.Wait {
		return overlay.Style(pal.Canvas).Render(" ")
	}
	return overlay.Cursor(" ", pal.Canvas, pal.Fg)
}
