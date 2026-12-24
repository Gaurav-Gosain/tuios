package app

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/integration"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func gatedKey(m *OS, key string, handle func(string) tea.Cmd) tea.Cmd {
	if !m.DialogTakesKey(key, false) {
		return nil
	}
	cmd := handle(key)
	m.DialogKeyDone(key)
	return cmd
}

type ruleCase struct {
	name, kind string
	person     bool
	paste      bool
	open       func(d *dialogKeysOS)
	send       func(d *dialogKeysOS)
	text       bool
	answer     rune
	runs       bool
}

func ruleCases() []ruleCase {
	upgrade := func(d *dialogKeysOS, change func(it *session.AttentionItem)) {
		it := askItem("u1", "work", "w1", "No", "Yes")
		change(&it)
		d.upgradeConfirm = upgradeConfirmState{open: &it}
	}
	unlock := func(stale bool) func(d *dialogKeysOS) {
		return func(d *dialogKeysOS) {
			d.worktreeUnlock = worktreeUnlockState{open: true, session: "fix", branch: "fix", path: "/work/fix", stale: stale}
		}
	}
	access := func(n int) func(d *dialogKeysOS) {
		return func(d *dialogKeysOS) {
			d.AttachedHost = ""
			for i := range n {
				d.Inbox.Items = append(d.Inbox.Items, accessAskItem(fmt.Sprint(i+1), "web", "type in other panes"))
			}
			d.OpenAccess("")
		}
	}
	prompt := func(kind string) func(d *dialogKeysOS) {
		return func(d *dialogKeysOS) {
			d.setPrompt(session.PromptPayload{Prompt: &session.PromptRequest{ID: "p", Kind: kind, Title: "Which branch?", Default: "main",
				Items: []session.PromptItem{{ID: "main", Title: "main"}, {ID: "next", Title: "next"}}}})
		}
	}
	restart := func(phase restartPhase) func(d *dialogKeysOS) {
		return func(d *dialogKeysOS) { d.restart.phase, d.restart.list.Cursor = phase, RestartRowCancel }
	}
	offer := func(phase offerPhase) func(d *dialogKeysOS) {
		return func(d *dialogKeysOS) {
			d.upgradeOffer.kind, d.upgradeOffer.to = offerUpgrade, "v2.0.0"
			d.OpenUpgradeOffer()
			d.upgradeOffer.phase = phase
			d.upgradeOffer.dlg.Focus = len(d.upgradeOfferButtons()) - 1
		}
	}
	file := func(p filePromptState) func(d *dialogKeysOS) {
		return func(d *dialogKeysOS) { d.filePrompt = p }
	}
	plugin := func(d *dialogKeysOS) {
		d.setPluginAsks([]session.PluginApprovalAsk{{ID: "dev.helper", Name: "Helper", Trust: "t"}})
	}
	copyOf := func(c copyDialog) func(d *dialogKeysOS) {
		return func(d *dialogKeysOS) {
			fresh := c
			d.openCopyDialog(&fresh)
		}
	}
	copySent := func(d *dialogKeysOS) { d.transfers.dialog.sent = true }
	then := func(steps ...func(d *dialogKeysOS)) func(d *dialogKeysOS) {
		return func(d *dialogKeysOS) {
			for i, step := range steps {
				if i > 0 {
					d.opened()
					d.wait(time.Second)
				}
				step(d)
			}
		}
	}
	keys := func(codes ...rune) func(d *dialogKeysOS) {
		return func(d *dialogKeysOS) {
			for _, k := range codes {
				d.press(k)
				d.Update(tea.FocusMsg{})
			}
		}
	}
	return []ruleCase{
		{name: "upgrade", kind: overlayKindUpgradeConfirm, open: func(d *dialogKeysOS) {
			upgrade(d, func(it *session.AttentionItem) {
				it.Upgrade = &session.UpgradeAsk{Version: "1.0", Binary: "/bin/tuios"}
			})
		}, send: func(d *dialogKeysOS) { d.upgradeConfirm.sent = true }},
		{name: "plugin change", kind: overlayKindUpgradeConfirm, open: func(d *dialogKeysOS) {
			upgrade(d, func(it *session.AttentionItem) {
				it.Plugin = &session.PluginTrustAsk{Change: "install", PluginApprovalAsk: helperAsk()}
			})
		}, send: func(d *dialogKeysOS) { d.upgradeConfirm.sent = true }},
		{name: "unlock", person: true, kind: overlayKindWorktreeUnlock, open: unlock(true), send: func(d *dialogKeysOS) { d.worktreeUnlock.sent = true }},
		{name: "unlock a live lock", person: true, kind: overlayKindWorktreeUnlock, open: then(unlock(false), keys(tea.KeyDown, tea.KeyEnter)), send: func(d *dialogKeysOS) { d.worktreeUnlock.sent = true }},
		{name: "secret", paste: true, kind: overlayKindAskpass, text: true, answer: 'x', open: func(d *dialogKeysOS) {
			d.AttachedHost = ""
			it := askItem("s1", d.sidebarCurrentSessionID(), d.GetFocusedWindow().ID)
			it.Secret = &session.SecretAsk{Kind: "password", Prompt: "Password for beta:", Program: "ssh beta"}
			d.Inbox.Items, d.Inbox.anySecret = []session.AttentionItem{it}, true
			d.syncAskpass()
		}, send: func(d *dialogKeysOS) { d.askpass.sent = true }},
		{name: "access", kind: overlayKindAccess, open: access(1), send: func(d *dialogKeysOS) { d.access.sent = true }},
		{name: "access list", kind: overlayKindAccess, open: access(2)},
		{name: "access to something else", kind: overlayKindAccess, open: then(access(1), func(d *dialogKeysOS) {
			d.Inbox.Items[0].Summary = "Let this agent answer questions for you?"
			d.syncAccess()
		})},
		{name: "prompt with a list", paste: true, kind: dialogKindPrompt, text: true, open: prompt(session.PromptPick)},
		{name: "prompt with a field", paste: true, kind: dialogKindPrompt, text: true, open: prompt(session.PromptInput)},
		{name: "switch session", kind: overlayKindJumpAsk, open: func(d *dialogKeysOS) {
			cmd, _ := d.askJump([]string{"main", "beta", "", "", ""})
			d.Update(cmd())
		}, send: func(d *dialogKeysOS) { d.jumpAsk.busy = true }},
		{name: "close session", person: true, kind: dialogKindSessionClose, open: func(d *dialogKeysOS) {
			d.closeElsewhere = &closeElsewhere{label: "Close session", question: "Close old-spike?", toll: sessionToll{Panes: 2}, run: func() tea.Cmd { return nil }}
			d.ShowSessionClose = true
		}},
		{name: "restart, reading", person: true, kind: overlayKindRestart, open: restart(restartReading)},
		{name: "restart", person: true, kind: overlayKindRestart, open: then(restart(restartReading), restart(restartConfirm)), send: restart(restartStopping), runs: true},
		{name: "restart, starting", person: true, kind: overlayKindRestart, open: restart(restartConfirm), send: restart(restartStarting), runs: true},
		{name: "restart, attaching", person: true, kind: overlayKindRestart, open: restart(restartConfirm), send: restart(restartReattaching), runs: true},
		{name: "restart, failed", kind: overlayKindRestart, open: then(restart(restartReattaching), restart(restartFailed))},
		{name: "upgrade offer, checking", person: true, kind: overlayKindUpgradeOffer, open: offer(offerChecking)},
		{name: "upgrade offer", person: true, kind: overlayKindUpgradeOffer, open: then(offer(offerChecking), offer(offerAsk))},
		{name: "upgrade offer, running", kind: overlayKindUpgradeOffer, open: offer(offerRunning)},
		{name: "upgrade offer, failed", kind: overlayKindUpgradeOffer, open: offer(offerFailed)},
		{name: "quit", person: true, kind: dialogKindQuit, open: func(d *dialogKeysOS) { openHarmlessQuit(d.OS) }},
		{name: "new file", person: true, paste: true, kind: dialogKindFile, text: true, open: file(filePromptState{Kind: filePromptCreate, Dir: "/work"})},
		{name: "rename a file", person: true, paste: true, kind: dialogKindFile, text: true, open: file(filePromptState{Kind: filePromptRename, Dir: "/work", Target: "notes.md"})},
		{name: "delete a file", person: true, kind: dialogKindFile, open: file(filePromptState{Kind: filePromptConfirm, Paths: []string{"/work/notes.md"}})},
		{name: "rename", person: true, paste: true, kind: dialogKindRename, text: true, open: func(d *dialogKeysOS) { d.BeginRenameWorkspace(1) }},
		{name: "new worktree", person: true, paste: true, kind: dialogKindWorktree, text: true, open: func(d *dialogKeysOS) { d.worktreePrompt.RepoRoot = "/work/api" }},
		{name: "plugin", kind: overlayKindPluginApproval, text: true, open: plugin, send: func(d *dialogKeysOS) { d.pluginApproval.busy = true }},
		{name: "plugin, deny again", kind: overlayKindPluginApproval, text: true, open: then(plugin, keys(tea.KeyUp, tea.KeyEnter)), send: func(d *dialogKeysOS) { d.pluginApproval.busy = true }},
		{name: "variables", kind: overlayKindEnvApproval, open: func(d *dialogKeysOS) {
			d.handleDirEnv(session.DirEnvPayload{Ask: &session.DirEnvAsk{Path: "/work/.tuios-env", Hash: "h1", Content: "FOO=1\n", Approved: true}})
		}, send: func(d *dialogKeysOS) { d.envApproval.busy = true }},
		{name: "integration", person: true, kind: overlayKindIntegrationAsk, open: func(d *dialogKeysOS) {
			d.integrationAsk = integrationAsk{open: true, verb: agentInstall, st: integration.Status{Name: "Claude Code"}, paths: []string{"~/.claude/settings.json"}, selected: integrationRowLater}
		}},
		{name: "simple controls", person: true, kind: overlayKindSimpleAsk, open: func(d *dialogKeysOS) {
			d.handleSimpleOverrides(simpleOverridesMsg{press: d.personPress(), overrides: []config.ProfileOverride{{Path: []string{"dock", "left"}, Label: "The left side of the dock"}}})
		}},
		{name: "cancel a copy", person: true, kind: overlayKindCopyDialog, open: copyOf(copyDialog{kind: copyDialogCancel, row: conflictRow(1)}), send: copySent},
		{name: "file is there", person: true, kind: overlayKindCopyDialog, open: copyOf(copyDialog{kind: copyDialogConflict, row: conflictRow(3), rows: copyConflictChoices}), send: copySent},
		{name: "the next file is there", kind: overlayKindCopyDialog, open: then(copyOf(copyDialog{kind: copyDialogConflict, row: conflictRow(3), rows: copyConflictChoices}), func(d *dialogKeysOS) {
			row := conflictRow(2)
			row.Conflicts[0].Rel = "todo.md"
			d.refreshCopyDialog(row)
		}), send: copySent},
		{name: "send to host", person: true, kind: overlayKindCopyDialog, open: func(d *dialogKeysOS) {
			d.openSendHosts(session.Endpoint{Path: "/work/notes.md"}, "notes.md", []string{"alpha", "beta"})
		}},
		{name: "send to folder", person: true, paste: true, kind: overlayKindCopyDialog, text: true, open: func(d *dialogKeysOS) {
			c := &copyDialog{kind: copyDialogSendDir, name: "notes.md", host: "beta"}
			c.input.Set(transferReceiveDir)
			d.transfers.dialog = c
		}},
		{name: "dropped file", kind: overlayKindCopyDialog, open: copyOf(copyDialog{kind: copyDialogDrop, drop: &dropAsk{paths: []string{"/work/notes.md"}, host: "beta", size: 1024}})},
	}
}

var neverSent = []string{dialogKindPrompt, dialogKindSessionClose, overlayKindUpgradeOffer, dialogKindQuit, dialogKindFile, dialogKindRename, dialogKindWorktree, overlayKindIntegrationAsk, overlayKindSimpleAsk}

var notDialogs = []string{
	overlayKindShot, "help", "launcher", "goto", "agentmail", "inbox", overlayKindFiles, overlayKindBuffers, overlayKindTransfers,
	"navigator", "layout", "hostpicker", overlayKindPorts, overlayKindSlowCmds, overlayKindLocate, "settings", "keybinds", "themepicker",
	"themeeditor", "presetpicker", "glyphpicker", "effectpicker", "dockeditor", "sectioneditor", "accent", overlayKindMachineSheet,
	overlayKindTaskCapture, overlayKindLogs, overlayKindMessage, overlayKindReleaseNotes, overlayKindHelpAnswer,
}

func (d *dialogKeysOS) state() string {
	var kinds []string
	for kind := range d.openOverlayKinds() {
		kinds = append(kinds, kind)
	}
	sort.Strings(kinds)
	file, copying := "", ""
	if d.FilePromptOpen() {
		file = fmt.Sprint(d.filePrompt.Kind, d.filePrompt.Input.String(), d.filePrompt.List.Cursor, d.filePrompt.Err)
	}
	if c := d.transfers.dialog; c != nil {
		copying = fmt.Sprint(c.kind, c.list.Cursor, c.all, c.sent, c.err, c.input.String())
	}
	return fmt.Sprint(kinds, d.dialogNow(), "|", d.Renaming(), d.rename.String(), "|", d.upgradeConfirm.selected, d.worktreeUnlock.selected, string(d.askpass.buf),
		"|", d.access.selected, d.access.listNav.Cursor, "|", d.paletteList.Cursor, d.paletteList.Query.String(), "|", d.jumpAsk.selected, d.closeList.Cursor,
		d.restart.list.Cursor, d.upgradeOffer.dlg.Focus, d.quitList.Cursor, "|", file, "|", d.worktreePrompt.Branch.String(), d.worktreePrompt.Err,
		"|", d.pluginApproval.selected, d.pluginApproval.typed, d.pluginApproval.err, "|", d.envApproval.selected, d.envApproval.err,
		"|", d.integrationAsk.selected, d.simpleAsk.selected, "|", copying, "|", len(d.cmds), d.FocusedWindow, d.QuitRequested)
}

func (d *dialogKeysOS) opened() {
	switch d.by {
	case "key":
		d.DialogKeyDone("enter")
	case "click":
		d.DialogClickDone()
	}
	d.Update(tea.FocusMsg{})
}

func (d *dialogKeysOS) hold(code rune) {
	d.t.Helper()
	msg := tea.KeyPressMsg{Code: code, IsRepeat: true}
	if code > ' ' && code < 0x7f {
		msg.Text = string(code)
	}
	if _, cmd := fuzzInput(msg, d.OS); cmd != nil {
		d.cmds = append(d.cmds, cmd)
	}
}

func (d *dialogKeysOS) click(x, y int) {
	d.t.Helper()
	if _, cmd := fuzzInput(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}, d.OS); cmd != nil {
		d.cmds = append(d.cmds, cmd)
	}
}

func (d *dialogKeysOS) screen() string {
	d.MarkAllDirty()
	return string(d.composeView())
}

func (d *dialogKeysOS) panel(c ruleCase) string {
	lines := strings.Split(ansi.Strip(d.screen()), "\n")
	h, _ := d.overlayHitByKind(c.hitKind())
	var out strings.Builder
	for y := h.OriginY; y < min(h.OriginY+h.Geo.Height, len(lines)); y++ {
		cells := []rune(lines[y])
		out.WriteString(string(cells[min(h.OriginX, len(cells)):min(h.OriginX+h.Geo.Width, len(cells))]))
		out.WriteByte('\n')
	}
	return out.String()
}

func (c ruleCase) hitKind() string {
	if c.kind == dialogKindPrompt {
		return "palette"
	}
	return c.kind
}

func (d *dialogKeysOS) rows(c ruleCase) (at [][2]int) {
	d.screen()
	h, _ := d.overlayHitByKind(c.hitKind())
	for _, r := range h.Rows {
		at = append(at, [2]int{h.OriginX + (r.Rect.X0+r.Rect.X1)/2, h.OriginY + r.Rect.Y0})
	}
	return at
}

func (d *dialogKeysOS) outside(c ruleCase) [2]int {
	d.screen()
	for y := range d.Height {
		for x := range d.Width {
			if h, ok := d.overlayHitAt(x, y); !ok || h.Kind != c.hitKind() {
				return [2]int{x, y}
			}
		}
	}
	d.t.Fatalf("%s covers the whole screen", c.name)
	return [2]int{}
}

func openRule(t *testing.T, c ruleCase, below ...func(d *dialogKeysOS)) *dialogKeysOS {
	t.Helper()
	d := newDialogKeysOS(t)
	d.SetInboxVerbCaller(d.Inbox.call, func() string { return "nonce" })
	for _, b := range below {
		b(d)
	}
	d.OverlayStack()
	c.open(d)
	d.Update(tea.FocusMsg{})
	if got := d.dialogKeys.now; got.kind != c.kind || got.sent {
		t.Fatalf("%s: the gate sees %+v, want an open %s", c.name, got, c.kind)
	}
	d.dialogKeys.own = false
	return d
}

func copiesBelow(d *dialogKeysOS) {
	d.applyTransferRow(conflictRow(1), false)
	d.OpenTransfers()
}

var ruleKeys = []rune{tea.KeyEnter, tea.KeyEscape, ' ', 'a', 'n', 'y', 'r', 'q', 'd', 'x', tea.KeyDown, tea.KeyTab}

// TestTheRulesKnowEveryDialog: each overlay is in the table of the rules or in
// the list of panels that ask nothing. A new dialog fails here until it is in
// the table, with each of its forms.
func TestTheRulesKnowEveryDialog(t *testing.T) {
	kinds, steps, sent := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, c := range ruleCases() {
		d := openRule(t, c)
		kinds[c.hitKind()] = true
		steps[fmt.Sprint(c.kind, d.dialogKeys.now.step)] = true
		if c.send != nil {
			c.send(d)
			d.Update(tea.FocusMsg{})
			if !d.dialogKeys.now.sent {
				t.Errorf("%s: its answer is on its way, and the gate does not see it", c.name)
			}
			sent[c.kind] = true
			steps[fmt.Sprint(c.kind, d.dialogKeys.now.step)] = true
		}
		if sent[c.kind] && slices.Contains(neverSent, c.kind) {
			t.Errorf("%s waits for a reply, and the test says that it never does", c.name)
		}
	}
	(&OS{}).eachOverlayGate(func(kind string, _ bool) bool {
		if kinds[kind] == slices.Contains(notDialogs, kind) {
			t.Errorf("the overlay %q must be in ruleCases or in notDialogs", kind)
		}
		return true
	})
	for _, c := range ruleCases() {
		if !sent[c.kind] && !slices.Contains(neverSent, c.kind) {
			t.Errorf("%s: no case with an answer on its way", c.kind)
		}
	}
	want := map[string]int{overlayKindRestart: int(restartFailed), overlayKindUpgradeOffer: int(offerFailed)}
	for k := copyDialogKind(1); (&copyDialog{kind: k}).title() != ""; k++ {
		want[overlayKindCopyDialog] = int(k)
	}
	for k := filePromptKind(1); (&OS{filePrompt: filePromptState{Kind: k}}).filePromptTitle() != ""; k++ {
		want[dialogKindFile] = int(k)
	}
	for kind, last := range want {
		for step := 1; step <= last; step++ {
			if !steps[fmt.Sprint(kind, step)] {
				t.Errorf("%s: form %d is not in the table", kind, step)
			}
		}
	}
}

// TestEveryDialogWaitsForQuiet: a dialog that opened, or that asks something
// else, takes no key and no click until the keyboard was quiet for half a
// second, and its answers are dim until then. A field that the person opened
// takes text at once.
func TestEveryDialogWaitsForQuiet(t *testing.T) {
	for _, c := range ruleCases() {
		d := openRule(t, c)
		field := d.dialogKeys.now.field
		before, dim, bar := d.state(), d.screen(), strings.Contains(d.panel(c), "▎")
		keys := ruleKeys
		if field {
			keys = []rune{tea.KeyEnter, tea.KeyEscape, tea.KeyEnter}
		}
		for _, k := range keys {
			d.press(k)
			if now := d.state(); now != before {
				t.Fatalf("%s: %q did something while the dialog waits\n%s\n%s", c.name, k, before, now)
			}
			for _, at := range append(d.rows(c), d.outside(c)) {
				d.click(at[0], at[1])
				if now := d.state(); now != before {
					t.Fatalf("%s: a click at %v did something while the dialog waits\n%s\n%s", c.name, at, before, now)
				}
			}
			d.wait(300 * time.Millisecond)
		}
		d.wait(190 * time.Millisecond)
		if d.press(tea.KeyEnter); d.state() != before {
			t.Errorf("%s: Enter answered 490 ms after the last key", c.name)
		}
		d.wait(dialogQuiet)
		if lit := d.screen(); !field && lit == dim {
			t.Errorf("%s: nothing shows that the dialog waits", c.name)
		} else if bar && !field {
			t.Errorf("%s: the cursor shows while the dialog waits", c.name)
		}
		if at := d.rows(c); len(at) > 0 {
			d.click(at[len(at)-1][0], at[len(at)-1][1])
			if d.state() == before {
				t.Errorf("%s: a click on the last answer did nothing after the wait", c.name)
			}
			d = openRule(t, c)
			d.wait(dialogQuiet)
		}
		if c.answer == 0 {
			c.answer = tea.KeyEnter
		}
		before = d.state()
		if d.press(c.answer); d.state() == before {
			t.Errorf("%s: %q did nothing after the wait", c.name, c.answer)
		}
	}
}

// TestADialogThatThePersonOpenedTakesAKeyAtOnce: the column "opened by the
// person" of the table. Such a dialog takes a different key and a click at
// once, and is not dim. The key that opened it, pressed again, waits. The
// other dialogs wait although a key was the last thing that happened.
func TestADialogThatThePersonOpenedTakesAKeyAtOnce(t *testing.T) {
	for _, c := range ruleCases() {
		for _, by := range []string{"key", "click"} {
			open := func() *dialogKeysOS {
				d := newDialogKeysOS(t)
				d.SetInboxVerbCaller(d.Inbox.call, func() string { return "nonce" })
				d.OverlayStack()
				d.by = by
				if by == "key" {
					d.DialogTakesKey("enter", false)
				} else {
					d.DialogTakesClick(0, 0)
				}
				c.open(d)
				d.opened()
				if got := d.dialogKeys.now; got.kind != c.kind {
					t.Fatalf("%s: the gate sees %+v", c.name, got)
				}
				return d
			}
			d := open()
			if d.dialogWaits() == c.person {
				t.Errorf("%s: opened with a %s, the dialog waits: %v", c.name, by, d.dialogWaits())
				continue
			}
			before := d.state()
			if dim := d.dialogUI(c.kind).Wait; dim == c.person && !d.dialogKeys.now.field {
				t.Errorf("%s: opened with a %s, the answers are dim: %v", c.name, by, dim)
			}
			if by == "key" {
				d.wait(100 * time.Millisecond)
				if d.press(tea.KeyEnter); d.state() != before {
					t.Errorf("%s: the Enter that opened it answered it", c.name)
				}
			}
			d = open()
			before = d.state()
			d.press(tea.KeyEscape)
			if took := d.state() != before; took != c.person {
				t.Errorf("%s: opened with a %s, Escape at once did something: %v", c.name, by, took)
			}
			d = open()
			before = d.state()
			if by == "click" {
				if d.click(0, 0); d.state() != before {
					t.Errorf("%s: the second half of a double click did something", c.name)
				}
				d = open()
			}
			if rows := d.rows(c); len(rows) > 0 {
				last := rows[len(rows)-1]
				d.click(last[0], last[1])
				if took := d.state() != before; took != c.person {
					t.Errorf("%s: opened with a %s, a click on an answer at once did something: %v", c.name, by, took)
				}
			}
		}
	}
}

// TestADialogThatComesAfterMoreKeysWaits: the dialog needs a reply first. With
// no key since the one that asked, it takes a key at once. With one, the person
// types something else, and the dialog waits.
func TestADialogThatComesAfterMoreKeysWaits(t *testing.T) {
	pressed := func(d *dialogKeysOS) { d.press1 = d.personPress() }
	ask := map[string][2]func(d *dialogKeysOS){
		"restart":       {func(d *dialogKeysOS) { d.restart.phase = restartReading }, func(d *dialogKeysOS) { d.restart.phase = restartConfirm }},
		"upgrade offer": {func(d *dialogKeysOS) { d.upgradeOffer.kind = offerUpgrade; d.OpenUpgradeOffer() }, func(d *dialogKeysOS) { d.upgradeOffer.phase = offerAsk }},
		"close link": {pressed, func(d *dialogKeysOS) {
			d.Update(windowLinkListedMsg{press: d.press1, target: tuiosLink{id: d.Windows[0].ID, close: true}})
		}},
		"copy here": {pressed, func(d *dialogKeysOS) {
			d.handleFarPath(farPathMsg{press: d.press1, act: pathActCopyHere, host: "beta", path: "/work/notes.md", exists: true})
		}},
		"simple": {pressed, func(d *dialogKeysOS) {
			d.handleSimpleOverrides(simpleOverridesMsg{press: d.press1, overrides: []config.ProfileOverride{{Path: []string{"dock", "left"}, Label: "The left side of the dock"}}})
		}},
	}
	for name, a := range ask {
		for _, more := range []bool{false, true} {
			d := newDialogKeysOS(t)
			d.by = "key"
			d.DialogTakesKey("enter", false)
			a[0](d)
			d.opened()
			d.wait(time.Second)
			if more {
				d.DialogTakesKey("l", false)
				d.DialogKeyDone("l")
			}
			d.wait(time.Second)
			a[1](d)
			d.Update(tea.FocusMsg{})
			if d.dialogNow().kind == "" {
				t.Fatalf("%s: no dialog", name)
			}
			if d.dialogWaits() != more {
				t.Errorf("%s: with a key since %v, the dialog waits: %v", name, more, d.dialogWaits())
			}
		}
	}
}

// TestAScriptOpensNothingForThePerson: a dialog that a script opened waits,
// although the person pressed a key before. It is the same for a dialog that
// needs a reply first, for each action that asks for one.
func TestAScriptOpensNothingForThePerson(t *testing.T) {
	who := map[string]struct {
		person bool
		do     func(d *dialogKeysOS, act func())
	}{
		"the person": {true, func(d *dialogKeysOS, act func()) {
			d.DialogTakesKey("q", false)
			act()
			d.DialogKeyDone("q")
		}},
		"the person, with a click": {true, func(d *dialogKeysOS, act func()) {
			d.DialogTakesClick(0, 0)
			act()
			d.DialogClickDone()
		}},
		"the person, with a release": {true, func(d *dialogKeysOS, act func()) {
			d.DialogTakesRelease()
			act()
			d.DialogClickDone()
		}},
		"send-keys": {false, func(d *dialogKeysOS, act func()) {
			d.ProcessingRemoteKeys = true
			d.DialogTakesKey("q", false)
			act()
			d.DialogKeyDone("q")
			d.ProcessingRemoteKeys = false
		}},
		"a tape": {false, func(d *dialogKeysOS, act func()) {
			d.pressingTapeKeys = true
			d.DialogTakesKey("q", false)
			act()
			d.DialogKeyDone("q")
			d.pressingTapeKeys = false
		}},
		"an action that a key of the person runs in a script": {false, func(d *dialogKeysOS, act func()) {
			before := actionRunner.Load()
			SetActionRunner(func(string, *OS) (bool, tea.Cmd) { act(); return true, nil })
			defer actionRunner.Store(before)
			d.DialogTakesKey("q", false)
			if err := d.RunAction("quit"); err != nil {
				d.t.Fatal(err)
			}
			d.DialogKeyDone("q")
		}},
		"nobody": {false, func(d *dialogKeysOS, act func()) {
			act()
			d.Update(tea.FocusMsg{})
		}},
	}
	path, err := config.GetConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(path) })
	if err := os.WriteFile(path, []byte("[appearance]\ndockbar_position = \"top\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	opens := map[string]func(d *dialogKeysOS) tea.Cmd{
		"quit": func(d *dialogKeysOS) tea.Cmd { openHarmlessQuit(d.OS); return nil },
		"simple": func(d *dialogKeysOS) tea.Cmd {
			ask := d.turnOnSimple()
			return func() tea.Msg {
				msg := ask().(simpleOverridesMsg)
				msg.err, msg.overrides = nil, []config.ProfileOverride{{Path: []string{"dock", "left"}, Label: "The left side of the dock"}}
				return msg
			}
		},
		"close link": func(d *dialogKeysOS) tea.Cmd {
			d.DaemonClient = session.NewTUIClient()
			defer func() { d.DaemonClient = nil }()
			return d.openWindowLink(tuiosLink{id: d.Windows[0].ID, close: true}, "")
		},
		"copy here": func(d *dialogKeysOS) tea.Cmd {
			d.transfers.call = func(string, map[string]any, time.Duration) (json.RawMessage, error) {
				return json.RawMessage(`{"exists":true}`), nil
			}
			return d.farPathAct("beta", "/work/notes.md", 0, pathActCopyHere)
		},
	}
	for by, w := range who {
		for name, open := range opens {
			d := newDialogKeysOS(t)
			d.DialogTakesKey("a", false)
			d.DialogKeyDone("a")
			var cmd tea.Cmd
			w.do(d, func() { cmd = open(d) })
			if cmd != nil {
				d.Update(cmd())
			}
			if d.dialogNow().kind == "" {
				t.Fatalf("%s, %s: no dialog", name, by)
			}
			if d.dialogWaits() == w.person {
				t.Errorf("%s, opened by %s: the dialog waits: %v", name, by, d.dialogWaits())
			}
		}
	}
}

// TestADialogBehindAnotherWaitsWhenItShows: a dialog came behind another dialog
// or panel, so the person did not see it. The key or the click that closes the
// one in front does not open the one behind, which waits as any other.
func TestADialogBehindAnotherWaitsWhenItShows(t *testing.T) {
	fronts := []struct {
		name        string
		open, close func(d *dialogKeysOS)
	}{
		{"unlock", func(d *dialogKeysOS) {
			d.worktreeUnlock = worktreeUnlockState{open: true, session: "front", stale: true}
		}, func(d *dialogKeysOS) { d.closeWorktreeUnlock() }},
		{"upgrade", func(d *dialogKeysOS) {
			it := askItem("front", "work", "w1", "No", "Yes")
			d.upgradeConfirm = upgradeConfirmState{open: &it}
		}, func(d *dialogKeysOS) { d.upgradeConfirm = upgradeConfirmState{} }},
		{"quit", func(d *dialogKeysOS) { openHarmlessQuit(d.OS) }, func(d *dialogKeysOS) { d.ShowQuitMenu = false }},
		{"colours", func(d *dialogKeysOS) { d.ShowAccentPicker = true }, func(d *dialogKeysOS) { d.ShowAccentPicker = false }},
	}
	for _, c := range ruleCases() {
		covered := c.kind == overlayKindUpgradeConfirm
		for _, f := range fronts {
			for _, by := range []string{"key", "click"} {
				show := func() *dialogKeysOS {
					d := openRule(t, c)
					want := d.dialogNow()
					d.dialogKeys = dialogKeys{}
					f.open(d)
					if d.dialogNow() == want || c.kind == overlayKindWorktreeUnlock && f.name == "unlock" || c.kind == overlayKindUpgradeConfirm {
						return nil
					}
					d.Update(tea.FocusMsg{})
					d.wait(time.Second)
					if by == "key" {
						d.DialogTakesKey("x", false)
						f.close(d)
						d.DialogKeyDone("x")
					} else {
						d.DialogTakesClick(0, 0)
						f.close(d)
						d.DialogClickDone()
					}
					d.Update(tea.FocusMsg{})
					if got := d.dialogKeys.now; got != want {
						t.Fatalf("%s behind %s: the gate sees %+v, want %+v", c.name, f.name, got, want)
					}
					return d
				}
				d := show()
				if d == nil {
					continue
				}
				covered = true
				if !d.dialogWaits() {
					t.Errorf("%s behind %s: a %s closed the front, and the dialog does not wait", c.name, f.name, by)
					continue
				}
				before := d.state()
				if d.press(tea.KeyEnter, tea.KeyEscape); d.state() != before {
					t.Errorf("%s behind %s: Enter or Escape at once did something", c.name, f.name)
				}
				if rows := d.rows(c); len(rows) > 0 {
					if d.click(rows[len(rows)-1][0], rows[len(rows)-1][1]); d.state() != before {
						t.Errorf("%s behind %s: a click at once did something", c.name, f.name)
					}
				}
			}
		}
		if !covered {
			t.Errorf("%s: no front covers it", c.name)
		}
	}
}

func (d *dialogKeysOS) paste(text string, clipboard bool) {
	d.t.Helper()
	var msg tea.Msg = tea.PasteMsg{Content: text}
	if clipboard {
		d.pasteAskedAt, d.pasteFor = time.Now(), d.dialogNow().question()
		msg = tea.ClipboardMsg{Content: text, Selection: 'c'}
	}
	if _, cmd := fuzzInput(msg, d.OS); cmd != nil {
		d.cmds = append(d.cmds, cmd)
	}
}

// TestAPasteGoesThroughTheGate: the column "paste" of the table. No dialog
// takes a paste while it waits or while its answer is on its way. After the
// wait, a dialog with a field takes it, and each other dialog drops it. The
// fields and the pane behind a dialog never get it.
func TestAPasteGoesThroughTheGate(t *testing.T) {
	for _, c := range ruleCases() {
		for _, clipboard := range []bool{false, true} {
			covers := false
			d := openRule(t, c, func(d *dialogKeysOS) {
				d.Mode = TerminalMode
				d.ShowHelp, d.HelpSearchMode = true, true
			})
			if d.dialogNow().kind != dialogKindRename {
				d.BeginRenameWorkspace(1)
				if covers = d.dialogNow().kind == c.kind; !covers {
					d.EndRename()
				}
			}
			d.ClipboardContent = ""
			behind := func() string {
				s := d.HelpSearchQuery() + d.ClipboardContent
				if covers {
					s += d.rename.String()
				}
				return s
			}
			before, back := d.state(), behind()
			d.wait(300 * time.Millisecond)
			d.paste("yes", clipboard)
			if d.state() != before || behind() != back {
				t.Errorf("%s: a paste (clipboard %v) did something while the dialog waits", c.name, clipboard)
			}
			d.wait(300 * time.Millisecond)
			if !d.dialogWaits() {
				t.Errorf("%s: the paste did not start the wait again", c.name)
			}
			d.wait(300 * time.Millisecond)
			before = d.state()
			d.paste("yes", clipboard)
			if took := d.state() != before; took != c.paste {
				t.Errorf("%s: the dialog took a paste (clipboard %v) after the wait: %v", c.name, clipboard, took)
			}
			if behind() != back {
				t.Errorf("%s: a paste (clipboard %v) went behind the dialog", c.name, clipboard)
			}
			if c.send == nil {
				continue
			}
			c.send(d)
			d.Update(tea.FocusMsg{})
			before = d.state()
			if d.paste("yes", clipboard); d.state() != before || behind() != back {
				t.Errorf("%s: a paste (clipboard %v) did something while the answer is on its way", c.name, clipboard)
			}
		}
	}
}

// TestAFieldThatThePersonOpenedTakesAPasteAtOnce: a rename that the last key
// opened takes a paste with no wait.
func TestAFieldThatThePersonOpenedTakesAPasteAtOnce(t *testing.T) {
	d := newDialogKeysOS(t)
	d.DialogTakesKey("r", false)
	d.BeginRenameWorkspace(1)
	d.rename.Set("")
	d.DialogKeyDone("r")
	if d.paste("one\n  two", false); d.rename.String() != "one two" {
		t.Errorf("the field has %q", d.rename.String())
	}
}

// TestAClipboardReplyGoesWhereItWasAsked: the reply comes after another dialog
// opened or after the dialog closed. It goes to no other place.
func TestAClipboardReplyGoesWhereItWasAsked(t *testing.T) {
	rename := func(d *dialogKeysOS) { d.BeginRenameWorkspace(1); d.rename.Set("") }
	for name, steps := range map[string][2]func(d *dialogKeysOS){
		"asked in the pane":   {func(*dialogKeysOS) {}, rename},
		"asked in the dialog": {rename, func(d *dialogKeysOS) { d.EndRename() }},
	} {
		d := newDialogKeysOS(t)
		d.Mode, d.ClipboardContent = TerminalMode, ""
		steps[0](d)
		d.Update(tea.FocusMsg{})
		_ = d.RequestHostPaste()
		steps[1](d)
		d.Update(tea.FocusMsg{})
		d.wait(time.Second)
		fuzzInput(tea.ClipboardMsg{Content: "yes", Selection: 'c'}, d.OS)
		if d.ClipboardContent != "" || d.rename.String() != "" {
			t.Errorf("%s: the pane got %q and the field %q", name, d.ClipboardContent, d.rename.String())
		}
	}
}

// TestAPasteIsNotTheKeyThatOpened: a paste after the key that asked makes the
// dialog wait, as a key does.
func TestAPasteIsNotTheKeyThatOpened(t *testing.T) {
	d := newDialogKeysOS(t)
	d.DialogTakesKey("x", false)
	press := d.personPress()
	d.DialogKeyDone("x")
	d.paste("yes", false)
	d.Update(windowLinkListedMsg{press: press, target: tuiosLink{id: d.Windows[0].ID, close: true}})
	if !d.ShowSessionClose || !d.dialogWaits() {
		t.Errorf("the dialog is open: %v, and waits: %v", d.ShowSessionClose, d.dialogWaits())
	}
}

// TestTheKeyForTheNewestMessageOpensNoAnswer: Ctrl+B j opens what the newest
// message is about, which can change before the key arrives, so the question
// waits. A click opens the message that the person sees, so the question takes
// a key at once.
func TestTheKeyForTheNewestMessageOpensNoAnswer(t *testing.T) {
	for _, target := range []NotifTarget{{DaemonUpgrade: true}, {AgentInstall: "claude-code"}} {
		for _, by := range []string{"key", "click"} {
			d := newDialogKeysOS(t)
			d.Notifications = []Notification{{ID: "n", Message: "A new version is ready.", Target: &target}}
			d.upgradeOffer.kind, d.upgradeOffer.to = offerUpgrade, "v2.0.0"
			if target.AgentInstall != "" {
				d.Client = ClientLocal
				d.agentsPage.overview = &integration.Overview{Harnesses: []integration.Status{{Harness: "claude-code", Name: "Claude Code", ConfigDirExists: true}}}
			}
			if by == "key" {
				d.DialogTakesKey("j", false)
				d.JumpToNotification()
				d.DialogKeyDone("j")
			} else {
				d.notifHit.Drawn = d.Notifications[0]
				d.DialogTakesClick(0, 0)
				d.clickVisibleNotification()
				d.DialogClickDone()
			}
			if d.dialogNow().kind == "" {
				t.Fatalf("%+v by %s: no question", target, by)
			}
			if d.dialogWaits() != (by == "key") {
				t.Errorf("%+v by %s: the question waits: %v", target, by, d.dialogWaits())
			}
		}
	}
}

// TestAClickOrAPasteEndsTheHoldOnAKey: Enter closed a dialog. Enter after a
// click or a paste is a new press, for the pane and for the next dialog.
func TestAClickOrAPasteEndsTheHoldOnAKey(t *testing.T) {
	for _, by := range []string{"nothing", "click", "paste"} {
		d := newDialogKeysOS(t)
		openHarmlessQuit(d.OS)
		d.SettleDialogForTest()
		if d.press(tea.KeyEnter); d.ShowQuitMenu {
			t.Fatal("Enter did not close the quit menu")
		}
		d.wait(200 * time.Millisecond)
		switch by {
		case "click":
			d.DialogTakesClick(0, 0)
			d.DialogClickDone()
		case "paste":
			d.paste("yes", false)
		}
		if got := d.DialogTakesKey("enter", false); got != (by != "nothing") {
			t.Errorf("after %s: Enter goes on: %v", by, got)
		}
	}
}

// TestOneClickCountsOnce: a click on a row of a panel is one press.
func TestOneClickCountsOnce(t *testing.T) {
	d := newDialogKeysOS(t)
	setTestSize(d.OS, 100, 30)
	copiesBelow(d)
	d.Update(tea.FocusMsg{})
	d.screen()
	hit, ok := d.overlayHitByKind(overlayKindTransfers)
	if !ok || len(hit.Rows) == 0 {
		t.Fatal("the panel is not on the screen")
	}
	before := d.dialogKeys.presses
	d.click(hit.OriginX+hit.Rows[0].Rect.X0+2, hit.OriginY+hit.Rows[0].Rect.Y0)
	if got := d.dialogKeys.presses - before; got != 1 {
		t.Errorf("the gate counted %d presses", got)
	}
}

// TestLeaderQuitAnswersAtAnySpeed: Ctrl+B q y quits with a pause at any place,
// from a pane and from window mode. The q pressed twice does not answer.
func TestLeaderQuitAnswersAtAnySpeed(t *testing.T) {
	for _, mode := range []Mode{TerminalMode, WindowManagementMode} {
		for pause := range 4 {
			for _, last := range []rune{'y', 'q'} {
				d := newDialogKeysOS(t)
				d.Mode, d.IsDaemonSession = mode, true
				fuzzInput(tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl}, d.OS)
				if pause&1 != 0 {
					d.wait(50 * time.Millisecond)
					d.Update(tea.FocusMsg{})
				}
				d.press('q')
				if !d.ShowQuitMenu {
					t.Fatal("the quit menu did not open")
				}
				if pause&2 != 0 {
					d.wait(50 * time.Millisecond)
					d.Update(tea.FocusMsg{})
				}
				if d.press(last); d.ShowQuitMenu != (last == 'q') {
					t.Errorf("mode %v, pauses %d: after %q the menu is open: %v", mode, pause, last, d.ShowQuitMenu)
				}
			}
		}
	}
}

// TestNoRepeatAnswersADialog: a key that repeats does not answer a dialog and
// does not close it, or what is below it. Two presses of Escape by hand still
// close two levels.
func TestNoRepeatAnswersADialog(t *testing.T) {
	for _, c := range ruleCases() {
		keys := ruleKeys[:len(ruleKeys)-2]
		if c.text {
			keys = []rune{tea.KeyEnter, tea.KeyEscape}
		}
		d := openRule(t, c, copiesBelow)
		d.wait(time.Second)
		before := d.state()
		for _, k := range keys {
			d.hold(k)
			d.wait(time.Second)
			d.hold(k)
			if now := d.state(); now != before {
				t.Fatalf("%s: a repeat of %q did something\n%s\n%s", c.name, k, before, now)
			}
			d.wait(time.Second)
		}
		for _, k := range keys {
			d.press(k)
			d.wait(50 * time.Millisecond)
			d = openRule(t, c, copiesBelow)
			d.press(k)
			d.dialogKeys.ready = true
			d.wait(50 * time.Millisecond)
			if d.press(k); d.state() != before {
				t.Fatalf("%s: %q answered 50 ms after itself\n%s\n%s", c.name, k, before, d.state())
			}
		}

		d = openRule(t, c, copiesBelow)
		d.wait(time.Second)
		d.press(tea.KeyEscape)
		if d.dialogKeys.now.sent {
			continue
		}
		if d.dialogNow().kind != "" || !d.transfers.open {
			t.Fatalf("%s: one Escape did not close the dialog alone: %s", c.name, d.state())
		}
		for range 30 {
			d.wait(40 * time.Millisecond)
			d.hold(tea.KeyEscape)
		}
		if !d.transfers.open {
			t.Errorf("%s: a held Escape closed the panel below", c.name)
		}
		d.wait(150 * time.Millisecond)
		if d.press(tea.KeyEscape); d.transfers.open {
			t.Errorf("%s: a second Escape by hand did not close the panel below", c.name)
		}
	}
}

// TestADialogWithAnAnswerOnItsWayTakesNothing: no key and no click does
// anything, on the dialog or behind it. After 20 seconds, Escape and a click
// outside close it. A daemon that restarts cannot be stopped, so its dialog
// stays.
func TestADialogWithAnAnswerOnItsWayTakesNothing(t *testing.T) {
	for _, c := range ruleCases() {
		if c.send == nil {
			continue
		}
		sent := func() *dialogKeysOS {
			d := openRule(t, c, copiesBelow)
			d.wait(time.Second)
			c.send(d)
			d.Update(tea.FocusMsg{})
			return d
		}
		d := sent()
		before, used := d.state(), d.dialogKeys.used
		clicks := append(d.rows(c), d.outside(c))
		d.screen()
		for y := range d.Height {
			if h, ok := d.overlayHitAt(d.Width/2, y); ok && h.Kind == overlayKindTransfers {
				clicks = append(clicks, [2]int{d.Width / 2, y})
			}
		}
		check := func(d *dialogKeysOS, what string) {
			t.Helper()
			if now := d.state(); now != before || d.dialogKeys.used != used {
				t.Fatalf("%s: %s did something while the answer is on its way\n%s\n%s", c.name, what, before, now)
			}
		}
		for _, k := range ruleKeys {
			d.press(k)
			check(d, fmt.Sprintf("%q", k))
			d.ProcessingRemoteKeys = true
			d.press(k)
			d.ProcessingRemoteKeys = false
			check(d, fmt.Sprintf("%q from a script", k))
			d.wait(time.Second)
		}
		for _, at := range clicks {
			d.click(at[0], at[1])
			check(d, fmt.Sprintf("a click at %v", at))
		}
		d.wait(6 * time.Second)
		d.press(tea.KeyEscape)
		check(d, "Escape after 18 seconds")
		d.wait(3 * time.Second)
		d.hold(tea.KeyEscape)
		check(d, "a repeat of Escape after 21 seconds")
		d.wait(time.Second)
		d.press(tea.KeyEscape)
		if gone := d.dialogNow().kind == ""; gone == c.runs {
			t.Errorf("%s: after Escape at 22 seconds the dialog is gone: %v", c.name, gone)
		}
		if !d.transfers.open {
			t.Errorf("%s: Escape closed the panel below too", c.name)
		}

		d = sent()
		d.wait(21 * time.Second)
		for _, at := range d.rows(c) {
			d.click(at[0], at[1])
			check(d, "a click on an answer after 21 seconds")
		}
		at := d.outside(c)
		d.click(at[0], at[1])
		if gone := d.dialogNow().kind == ""; gone == c.runs {
			t.Errorf("%s: after a click outside at 21 seconds the dialog is gone: %v", c.name, gone)
		}
		if !d.transfers.open {
			t.Errorf("%s: a click outside closed the panel below too", c.name)
		}
	}
}

// TestOnlyTheKeyThatClosedADialogIsKept: the key that closed a dialog does not
// go to the pane for half a second, and each other key does. When the person
// typed another key, the first one is a new press. A click keeps nothing.
func TestOnlyTheKeyThatClosedADialogIsKept(t *testing.T) {
	kept := func(d *dialogKeysOS, name, key string) {
		t.Helper()
		if d.dialogNow().kind != "" {
			t.Fatalf("%s: the dialog is still open", name)
		}
		d.wait(100 * time.Millisecond)
		other := map[string]string{"esc": "enter", "enter": "esc"}[key]
		after := d.dialogKeys
		if d.DialogTakesKey(key, false) {
			t.Errorf("%s: a second %s goes to the pane", name, key)
		}
		d.wait(100 * time.Millisecond)
		for _, k := range []string{"a", "n", "space", other, key} {
			if !d.DialogTakesKey(k, false) {
				t.Errorf("%s: %q does not go to the pane after the dialog closed with %s and the person typed on", name, k, key)
			}
		}
		d.dialogKeys = after
		d.wait(dialogQuiet)
		if !d.DialogTakesKey(key, false) {
			t.Errorf("%s: %s stays away from the pane after half a second", name, key)
		}
	}
	for _, c := range ruleCases() {
		d := openRule(t, c)
		d.wait(time.Second)
		d.press(tea.KeyEscape)
		if !d.dialogKeys.now.sent {
			kept(d, c.name, "esc")
		}
		if c.send != nil && !c.runs {
			d = openRule(t, c)
			d.wait(time.Second)
			d.DialogTakesKey("enter", false)
			c.send(d)
			d.DialogKeyDone("enter")
			d.wait(time.Second)
			d.press('a')
			d.dropDialog()
			d.Update(tea.FocusMsg{})
			kept(d, c.name+", after the reply", "enter")
		}
		if c.kind == dialogKindRename {
			continue
		}
		d = openRule(t, c)
		d.wait(time.Second)
		at := d.outside(c)
		if d.click(at[0], at[1]); d.dialogNow().kind != "" {
			continue
		}
		for _, k := range []string{"enter", "esc", "a"} {
			if !d.DialogTakesKey(k, false) {
				t.Errorf("%s: %q stays away from the pane after a click closed the dialog", c.name, k)
			}
		}
	}
}

// TestALetterThatClosedADialogIsKeptOnlyWhileItRepeats: n closes the quit menu.
// The next n is text for the pane, and the repeats of the first one are not.
func TestALetterThatClosedADialogIsKeptOnlyWhileItRepeats(t *testing.T) {
	open := func() *dialogKeysOS {
		d := newDialogKeysOS(t)
		openHarmlessQuit(d.OS)
		d.Update(tea.FocusMsg{})
		d.wait(time.Second)
		if d.press('n'); d.ShowQuitMenu {
			t.Fatal("n did not close the quit menu")
		}
		return d
	}
	d := open()
	for range 30 {
		d.wait(40 * time.Millisecond)
		if d.DialogTakesKey("n", false) {
			t.Fatal("a held n goes to the pane")
		}
	}
	d = open()
	d.wait(150 * time.Millisecond)
	if !d.DialogTakesKey("n", false) {
		t.Error("the next n does not go to the pane")
	}
}

// TestEnterSendsTheFolderThatWasTypedFast: Enter picks the host, and the next
// Enter sends, however fast the folder was typed between the two.
func TestEnterSendsTheFolderThatWasTypedFast(t *testing.T) {
	d := newDialogKeysOS(t)
	d.openSendHosts(session.Endpoint{Path: "/work/notes.md"}, "notes.md", []string{"beta"})
	d.Update(tea.FocusMsg{})
	d.wait(time.Second)
	d.press(tea.KeyEnter)
	d.Update(tea.FocusMsg{})
	for _, k := range "/x" {
		d.wait(20 * time.Millisecond)
		d.press(k)
	}
	if got := d.transfers.dialog; got == nil || got.kind != copyDialogSendDir {
		t.Fatal("the folder question is not open")
	}
	d.wait(20 * time.Millisecond)
	if d.press(tea.KeyEnter); d.CopyDialogOpen() && !d.dialogKeys.now.sent {
		t.Error("Enter did not send the folder that was typed")
	}
}

// TestARenameKeepsItsFirstLetter: r opens the rename field, and a name that
// starts with r keeps that letter. The repeats of a held r stay out.
func TestARenameKeepsItsFirstLetter(t *testing.T) {
	d := newDialogKeysOS(t)
	d.DialogTakesKey("r", false)
	d.BeginRenameWorkspace(1)
	d.rename.Set("")
	d.DialogKeyDone("r")
	d.hold('r')
	if got := d.rename.String(); got != "" {
		t.Errorf("a held r typed %q", got)
	}
	d.wait(20 * time.Millisecond)
	d.press('r', 'e')
	if got := d.rename.String(); got != "re" {
		t.Errorf("the field holds %q, want re", got)
	}
}

// TestHeldArrowsStillMove: the rule about repeats leaves a held Down alone.
func TestHeldArrowsStillMove(t *testing.T) {
	d := newDialogKeysOS(t)
	d.applyTransferRow(conflictRow(1), false)
	d.OpenTransfers()
	d.TransfersAnswer()
	d.Update(tea.FocusMsg{})
	d.wait(time.Second)
	d.press(tea.KeyDown)
	d.hold(tea.KeyDown)
	if got := d.transfers.dialog.list.Cursor; got != 2 {
		t.Errorf("a held Down moved to answer %d, want 2", got)
	}
}
