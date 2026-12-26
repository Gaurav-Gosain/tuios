package app

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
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
	dialogPaste      = "paste"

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
	open      []string
	fresh     bool
	pressing  bool
	known     bool
	ready     bool
	quietFrom time.Time
	sentAt    time.Time
	last      string
	lastAt    time.Time
	clicked   bool
	used      string
	usedUntil time.Time
	ticking   bool
	own       bool
	opener    string
	byClick   bool
	presses   int
	openedAt  int
	asked     int
	clickX    int
	clickY    int
}

type dialogQuietMsg struct{}

func (m *OS) dialogNow() dialogID {
	for id := range m.dialogs {
		return id
	}
	return dialogID{}
}

func (m *OS) dialogs(yield func(dialogID) bool) {
	if m.UpgradeConfirmOpen() && !yield(dialogID{kind: overlayKindUpgradeConfirm, id: m.upgradeConfirm.open.ID, sent: m.upgradeConfirm.sent}) {
		return
	}
	if u := &m.worktreeUnlock; m.WorktreeUnlockOpen() && !yield(dialogID{kind: overlayKindWorktreeUnlock, id: u.session, armed: u.second, sent: u.sent}) {
		return
	}
	if m.AskpassOpen() && !yield(dialogID{kind: overlayKindAskpass, id: m.askpass.open.ID, sent: m.askpass.sent}) {
		return
	}
	if m.AccessOpen() && !yield(m.accessDialogID()) {
		return
	}
	if (m.TaskCaptureOpen() || m.MachineSheetOpen()) && !yield(dialogID{}) {
		return
	}
	if m.PromptOpen() && !yield(dialogID{kind: dialogKindPrompt, id: m.prompt.req.ID}) {
		return
	}
	if m.JumpAskOnTop() && !yield(m.jumpDialogID()) {
		return
	}
	if m.ShowSessionClose && !yield(dialogID{kind: dialogKindSessionClose, id: m.SessionCloseTarget + "\x00" + m.SessionCloseWindow, step: m.SessionCloseWorkspace}) {
		return
	}
	if r := &m.restart; m.DaemonRestartOpen() && !yield(dialogID{kind: overlayKindRestart, id: strconv.Itoa(r.gen), step: int(r.phase), sent: r.running(), loading: r.phase == restartReading}) {
		return
	}
	if u := &m.upgradeOffer; m.UpgradeOfferOpen() && !yield(dialogID{kind: overlayKindUpgradeOffer, id: strconv.Itoa(u.gen), step: int(u.phase), loading: u.phase == offerChecking}) {
		return
	}
	if (m.HintsOpen() || m.PaneLabelsOpen()) && !yield(dialogID{}) {
		return
	}
	if m.ShowQuitMenu && !yield(dialogID{kind: dialogKindQuit}) {
		return
	}
	if (m.ContextMenuActive() || m.PathPickerOpen() || m.Menu != "" && m.menuOrigin.Set || m.ReviewOpen() || m.ShowAccentPicker) && !yield(dialogID{}) {
		return
	}
	if m.Renaming() && !yield(dialogID{kind: dialogKindRename, field: true}) {
		return
	}
	if p := &m.filePrompt; m.FilePromptOpen() && !yield(dialogID{kind: dialogKindFile, id: cmp.Or(p.Target, strings.Join(p.Paths, "\x00")), step: int(p.Kind), field: m.filePromptTyping()}) {
		return
	}
	if m.WorktreePromptOpen() && !yield(dialogID{kind: dialogKindWorktree, field: true}) {
		return
	}
	if p := &m.pluginApproval; m.PluginApprovalOpen() && !yield(dialogID{kind: overlayKindPluginApproval, id: pluginAskKey(*p.open), armed: p.denyArmed, sent: p.busy}) {
		return
	}
	if e := &m.envApproval; m.EnvApprovalOpen() && !yield(dialogID{kind: overlayKindEnvApproval, id: e.open.Path + "\x00" + e.open.Hash, sent: e.busy}) {
		return
	}
	if m.IntegrationAskOpen() && !yield(dialogID{kind: overlayKindIntegrationAsk, id: m.integrationAsk.st.Harness, step: int(m.integrationAsk.verb)}) {
		return
	}
	if m.SimpleAskOpen() && !yield(dialogID{kind: overlayKindSimpleAsk}) {
		return
	}
	if m.JumpAskOpen() && !yield(m.jumpDialogID()) {
		return
	}
	if m.CopyDialogOpen() {
		yield(m.copyDialogID())
	}
}

func (m *OS) dialogOnPanel(kind string) dialogID {
	if kind == "palette" {
		kind = dialogKindPrompt
	}
	for id := range m.dialogs {
		if id.kind == kind {
			return id
		}
	}
	return dialogID{}
}

func (m *OS) accessDialogID() dialogID {
	if m.access.item.ID == "" {
		return dialogID{kind: overlayKindAccess}
	}
	return dialogID{kind: overlayKindAccess, id: m.access.item.ID, step: m.access.asked, sent: m.access.sent}
}

func (m *OS) copyDialogID() dialogID {
	d := m.transfers.dialog
	id := dialogID{kind: overlayKindCopyDialog, id: d.row.ID, step: int(d.kind), field: d.kind == copyDialogSendDir, sent: d.sent}
	if len(d.row.Conflicts) > 0 {
		id.id += "\x00" + d.row.Conflicts[0].Rel
	}
	return id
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
	d.asked, d.pressing = 0, false
	d.fresh = !slices.Contains(d.open, id.kind)
	d.open = d.open[:0]
	for behind := range m.dialogs {
		if behind.kind != "" {
			d.open = append(d.open, behind.kind)
		}
	}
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
	if loaded || personOpens(id) && asked == d.presses && asked > 0 {
		d.own = true
		if !loaded {
			d.opener, d.byClick, d.openedAt = d.last, d.clicked, d.presses
		}
	}
}

func (m *OS) noteOwnDialog() {
	d := &m.dialogKeys
	before := d.now
	m.noteDialog()
	nextPage := before.kind == d.now.kind && before.id == d.now.id
	if before == d.now || !personOpens(d.now) || !d.fresh && !nextPage {
		return
	}
	d.own, d.opener, d.byClick, d.openedAt = true, d.last, d.clicked, d.presses
}

func personOpens(id dialogID) bool {
	switch id.kind {
	case overlayKindWorktreeUnlock, dialogKindSessionClose, dialogKindQuit, dialogKindFile, dialogKindRename, dialogKindWorktree, overlayKindIntegrationAsk, overlayKindSimpleAsk:
		return true
	case overlayKindRestart:
		return id.step == int(restartReading) || id.step == int(restartConfirm)
	case overlayKindUpgradeOffer:
		return id.step == int(offerChecking) || id.step == int(offerAsk)
	case overlayKindCopyDialog:
		return id.step != int(copyDialogDrop)
	}
	return false
}

func (m *OS) personPress() int {
	if !m.dialogKeys.pressing || m.notThePersonsAction() {
		return 0
	}
	return m.dialogKeys.presses
}

func (m *OS) dialogWaits() bool {
	d := &m.dialogKeys
	return d.now.kind != "" && !d.now.sent && !d.ready && !d.own && dialogClock().Sub(d.quietFrom) < dialogQuiet
}

func (m *OS) dialogUI(kind string) *chromekit.Palette {
	pal := m.overlayUI()
	now := m.dialogKeys.now
	if !(now.kind == kind && !now.field && m.dialogWaits()) {
		return pal
	}
	p := *pal
	p.Wait = true
	return &p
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

// DialogTakesKey reports whether key may go on to the dialog on top, or to the
// screen when no dialog is open. held says that the host marked key as the
// repeat of a key that is down. It decides for every dialog, so no dialog
// looks at the time or at its own answer:
//
//   - A dialog takes no key until the keyboard was quiet for half a second.
//     Each key starts that time again. A field takes text at once, and only
//     Enter and Escape wait.
//   - A dialog that the last key or click of the person opened takes each other
//     key at once. Only that same key waits. A dialog that was open behind
//     another one, that needed a reply first and got a key before it, or that a
//     script or the key for the newest message opened, waits.
//   - A key that repeats does not answer and does not close.
//   - A dialog whose answer is on its way takes no key. When no reply comes for
//     a long time, Escape closes it.
//   - The key that closed a dialog does not go to the pane for half a second,
//     or until another key, a click or a paste comes. Escape still closes what is open below,
//     and a letter is kept only while it repeats.
//
// A key from a script or from another machine is kept only from a dialog whose
// answer is on its way.
func (m *OS) DialogTakesKey(key string, held bool) bool {
	m.noteDialog()
	return m.dialogTakesPress(key, held, false)
}

func (m *OS) dialogTakesPress(key string, held, opened bool) bool {
	d := &m.dialogKeys
	at := dialogClock()
	script := m.ProcessingRemoteKeys || m.pressingTapeKeys
	repeat := false
	if !script {
		repeat = held || key == d.last && at.Sub(d.lastAt) < dialogRepeat
		d.last, d.lastAt, d.clicked = key, at, false
		d.presses++
		d.pressing = true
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
	case d.own && !d.ready && (opened || key == d.opener) && at.Sub(d.quietFrom) < dialogQuiet:
		return m.waitingDialogTakes(key, held || opened, repeat, at)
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
// takes no click, and nothing behind it does. A click on a panel that was drawn
// for another question than the one open now does nothing. When no reply comes
// for a long time, a click outside a dialog closes it.
func (m *OS) DialogTakesClick(x, y int) bool {
	m.noteDialog()
	d := &m.dialogKeys
	hit, over := m.overlayHitAt(x, y)
	opened := d.openedByClickAt(x, y)
	d.last, d.clicked, d.clickX, d.clickY = dialogClick, true, x, y
	d.presses++
	d.pressing = true
	if d.now.kind == "" {
		d.used = ""
	}
	if over && hit.dialog.question() != m.dialogOnPanel(hit.Kind).question() {
		return false
	}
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
	if m.dialogWaits() || d.own && !d.ready && opened && dialogClock().Sub(d.quietFrom) < dialogQuiet {
		return false
	}
	d.ready, d.used = true, ""
	return true
}

func (d *dialogKeys) openedByClickAt(x, y int) bool {
	return d.byClick && d.clicked && y == d.clickY && max(x-d.clickX, d.clickX-x) <= 1
}

// DialogHintKeyAt returns the key of the hint at (x, y) of the dialog on top.
// It is empty when the panel there was drawn for another dialog or question.
func (m *OS) DialogHintKeyAt(x, y int) string {
	now := m.dialogNow()
	h, ok := m.overlayHitAt(x, y)
	if !ok || now.kind == "" || h.dialog.question() != now.question() {
		return ""
	}
	return hintKeyAt(h.Geo.Hints, x-h.OriginX, y-h.OriginY)
}

// DialogTakesHint reports whether a click on the hint for key may press key. It
// holds the click to the rules of DialogTakesKey. The second click of a double
// click that opened the dialog is held as a key that repeats is.
func (m *OS) DialogTakesHint(key string, x, y int) bool {
	m.noteDialog()
	d := &m.dialogKeys
	takes := m.dialogTakesPress(key, false, d.openedByClickAt(x, y))
	d.clicked, d.clickX, d.clickY = true, x, y
	return takes
}

// PathPickerHintKeyAt returns the key of the path picker's hint at (x, y).
func (m *OS) PathPickerHintKeyAt(x, y int) string {
	p := m.pathPicker
	if p == nil || !p.visible || m.dialogKeys.now.kind != "" {
		return ""
	}
	return hintKeyAt(p.hints, x-p.boundsX, y-p.boundsY)
}

func hintKeyAt(hints []overlay.HintHit, x, y int) string {
	for _, hint := range hints {
		if !hint.Contains(x, y) {
			continue
		}
		col := x - hint.X0
		if hint.Chip {
			col--
		}
		switch hint.Key {
		case overlay.EnterGlyph:
			return dialogKeyEnter
		case "⇧tab":
			return "shift+tab"
		case "pgdn":
			return "pgdown"
		case "pgup pgdn":
			if col < len("pgup") {
				return "pgup"
			}
			return "pgdown"
		case "↑↓":
			if col <= 0 {
				return "up"
			}
			return "down"
		}
		if up, down, pair := strings.Cut(hint.Key, "/"); pair {
			if col < utf8.RuneCountInString(up) {
				return up
			}
			return down
		}
		return hint.Key
	}
	return ""
}

// DialogTakesRelease tells the gate that the person released a mouse button.
func (m *OS) DialogTakesRelease() {
	m.noteDialog()
	m.dialogKeys.pressing = true
}

// DialogPaste gives a paste to the dialog on top. It reports false when no
// dialog is on top. A dialog that DialogTakesKey keeps the keys from takes no
// paste, and a dialog with no field drops it.
func (m *OS) DialogPaste(text string) (cmd tea.Cmd, onTop bool) {
	m.noteDialog()
	d := &m.dialogKeys
	d.last, d.clicked = dialogPaste, false
	d.presses++
	paste, onTop := m.DialogField()
	if !onTop {
		d.used = ""
	}
	if m.dialogWaits() {
		d.quietFrom = dialogClock()
		return nil, true
	}
	if paste == nil || d.now.sent {
		return nil, onTop
	}
	d.ready, d.used = true, ""
	return paste(text), true
}

// DialogField returns what puts a paste in the field of the dialog on top. It
// is nil when that dialog has no field. onTop is false when no dialog is on
// top.
func (m *OS) DialogField() (paste func(string) tea.Cmd, onTop bool) {
	now := m.dialogNow()
	line := func(put func(string)) func(string) tea.Cmd {
		return func(s string) tea.Cmd {
			put(PasteLine(s))
			return nil
		}
	}
	switch now.kind {
	case "":
		return nil, false
	case overlayKindAskpass:
		return func(s string) tea.Cmd {
			m.AskpassPaste(s)
			return nil
		}, true
	case dialogKindPrompt:
		return func(s string) tea.Cmd {
			cmd, _ := m.ListPickerPaste(PasteLine(s))
			return cmd
		}, true
	}
	if !now.field {
		return nil, true
	}
	switch now.kind {
	case dialogKindRename:
		return line(m.RenameAppend), true
	case dialogKindFile:
		return line(m.FilePromptType), true
	case dialogKindWorktree:
		return line(m.WorktreePromptType), true
	case overlayKindCopyDialog:
		return line(m.CopyDialogPaste), true
	}
	return nil, true
}

// PasteLine makes one line of a paste: no control characters, and one space
// for each run of white space.
func PasteLine(content string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.Join(strings.Fields(content), " "))
}

// DialogClickDone records what a click, or its release, opened.
func (m *OS) DialogClickDone() { m.noteOwnDialog() }

// SettleDialogForTest makes the dialog on top take answers, as if it was open
// for a while. Tests use it. Production code never calls it.
func (m *OS) SettleDialogForTest() {
	m.noteDialog()
	m.dialogKeys.ready, m.dialogKeys.last = true, ""
}

func waitingText(text []string, note string, width int, pal *chromekit.Palette) []string {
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

func fieldCaret(pal *chromekit.Palette) string {
	if pal.Wait {
		return overlay.PlainText(pal.Canvas, " ")
	}
	return overlay.Cursor(" ", pal.Canvas, pal.Fg)
}
