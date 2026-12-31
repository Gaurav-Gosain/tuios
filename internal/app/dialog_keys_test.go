package app

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

type dialogKeysOS struct {
	*OS
	t     *testing.T
	calls []string
	wait  func(time.Duration)
	cmds  []tea.Cmd

	by     string
	press1 int
}

func newDialogKeysOS(t *testing.T) *dialogKeysOS {
	t.Helper()
	m, wait := jumpAskTestOS(t)
	m.DaemonClient = nil
	m.Settings.Motion = config.MotionNone
	d := &dialogKeysOS{OS: m, t: t, wait: wait}
	m.transfers.call = func(verb string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
		if c, ok := p["choice"].(string); ok {
			verb += " " + c
		}
		d.calls = append(d.calls, verb)
		return json.RawMessage(`{}`), nil
	}
	m.Update(tea.FocusMsg{})
	return d
}

func (d *dialogKeysOS) press(codes ...rune) {
	d.t.Helper()
	for _, c := range codes {
		msg := tea.KeyPressMsg{Code: c}
		if c > ' ' && c < 0x7f {
			msg.Text = string(c)
		}
		if _, cmd := fuzzInput(msg, d.OS); cmd != nil {
			d.cmds = append(d.cmds, cmd)
		}
	}
}

func (d *dialogKeysOS) answer() {
	d.t.Helper()
	cmds := d.cmds
	d.cmds = nil
	for _, cmd := range cmds {
		if msg := cmd(); msg != nil {
			d.Update(msg)
		}
	}
}

func (d *dialogKeysOS) openJump() {
	d.t.Helper()
	cmd, refusal := d.askJump([]string{"main", "beta", "", "", ""})
	if refusal != "" {
		d.t.Fatal(refusal)
	}
	d.Update(cmd())
	if !d.JumpAskOpen() {
		d.t.Fatal("the question did not open")
	}
	d.wait(time.Second)
}

func openHarmlessQuit(m *OS) {
	m.ShowQuitMenu, m.QuitMenuItems = true, []QuitMenuItem{{Label: "Cancel", Kind: QuitCancel}, {Label: "Cancel", Kind: QuitCancel}}
}

// TestAnAnswerDoesNotReachTheDialogBelow: the question about another session
// covers a dialog. The key that answers it, pressed again at once or while the
// answer is on its way, does nothing to the dialog below.
func TestAnAnswerDoesNotReachTheDialogBelow(t *testing.T) {
	below := map[string]struct {
		open func(m *OS)
		up   func(m *OS) bool
	}{
		"quit":          {openHarmlessQuit, func(m *OS) bool { return m.ShowQuitMenu }},
		"close session": {func(m *OS) { m.ShowSessionClose = true }, func(m *OS) bool { return m.ShowSessionClose }},
	}
	for name, b := range below {
		for _, keys := range [][]rune{
			{tea.KeyDown, tea.KeyEnter, tea.KeyEnter},
			{tea.KeyDown, tea.KeyEnter, tea.KeyEscape},
			{tea.KeyDown, tea.KeyEnter, tea.KeyDown, tea.KeyEnter},
			{tea.KeyEnter, tea.KeyEnter},
			{tea.KeyEscape, tea.KeyEnter},
		} {
			d := newDialogKeysOS(t)
			b.open(d.OS)
			d.openJump()
			d.press(keys...)
			if !b.up(d.OS) {
				t.Errorf("%s: %v closed the dialog below the question", name, keys)
			}
		}
	}
}

// TestDoubleEscapeClosesTwoLevels: a fast second Escape closes the dialog or
// the panel below the question. The next one is kept from the pane for half a
// second.
func TestDoubleEscapeClosesTwoLevels(t *testing.T) {
	below := map[string]struct {
		open func(m *OS)
		up   func(m *OS) bool
	}{
		"quit":          {openHarmlessQuit, func(m *OS) bool { return m.ShowQuitMenu }},
		"close session": {func(m *OS) { m.ShowSessionClose = true }, func(m *OS) bool { return m.ShowSessionClose }},
		"copies":        {func(m *OS) { m.OpenTransfers() }, func(m *OS) bool { return m.transfers.open }},
	}
	for name, b := range below {
		d := newDialogKeysOS(t)
		b.open(d.OS)
		d.Update(tea.FocusMsg{})
		d.openJump()
		d.press(tea.KeyEscape)
		if d.JumpAskOpen() || !b.up(d.OS) {
			t.Fatalf("%s: one Escape did not close the question alone", name)
		}
		d.wait(150 * time.Millisecond)
		d.press(tea.KeyEscape)
		if b.up(d.OS) {
			t.Errorf("%s: a fast second Escape did not close it", name)
		}
		d.wait(150 * time.Millisecond)
		if d.DialogTakesKey("esc", false) {
			t.Errorf("%s: a fast third Escape goes to the pane", name)
		}
		d.wait(time.Second)
		if !d.DialogTakesKey("esc", false) {
			t.Errorf("%s: Escape after a pause does not go to the pane", name)
		}
	}
}

// TestAnAnswerThatIsOnItsWayKeepsItsDialog: Go to keeps its question on the
// screen until the session was read. The next key after that is not for the
// pane or the dialog that shows then.
func TestAnAnswerThatIsOnItsWayKeepsItsDialog(t *testing.T) {
	d := newDialogKeysOS(t)
	d.SetSessionSwitchHookForTest(func(string, string) error { return nil })
	openHarmlessQuit(d.OS)
	d.openJump()
	d.press(tea.KeyDown, tea.KeyEnter)
	if !d.JumpAskOpen() {
		t.Fatal("the question went away before the session was read")
	}
	d.wait(time.Second)
	d.press(tea.KeyEnter)
	d.answer()
	if d.JumpAskOpen() {
		t.Fatal("the question stayed after the session was read")
	}
	d.press(tea.KeyEnter)
	if !d.ShowQuitMenu {
		t.Error("Enter went to the quit menu at the moment that the question closed")
	}
}

// TestDoubleEnterAnswersACopyOnce: Enter on File is there sends one answer. It
// does not open the same question again from the Copies panel below.
func TestDoubleEnterAnswersACopyOnce(t *testing.T) {
	d := newDialogKeysOS(t)
	d.applyTransferRow(conflictRow(1), false)
	d.Update(tea.FocusMsg{})
	d.OpenTransfers()
	d.TransfersAnswer()
	d.Update(tea.FocusMsg{})
	d.wait(time.Second)
	d.press(tea.KeyEnter, tea.KeyEnter, tea.KeyEnter)
	d.answer()
	d.press(tea.KeyEnter, tea.KeyEnter)
	d.answer()
	if want := []string{"transfer-answer skip"}; !slices.Equal(d.calls, want) {
		t.Errorf("the calls were %v, want %v", d.calls, want)
	}
	if d.CopyDialogOpen() {
		t.Error("the question is on the screen again")
	}
}

// TestAConflictThatEndedClosesItsQuestion: another client or the copy itself
// answered, so the question has nothing left to ask.
func TestAConflictThatEndedClosesItsQuestion(t *testing.T) {
	d := newDialogKeysOS(t)
	d.applyTransferRow(conflictRow(1), false)
	d.OpenTransfers()
	d.TransfersAnswer()
	row := conflictRow(1)
	row.State, row.Conflicts, row.ConflictCount = "running", nil, 0
	d.applyTransferRow(row, false)
	if d.CopyDialogOpen() {
		t.Error("the question stayed for a copy that asks nothing")
	}
}

// TestDoubleEnterSendsNothing: Enter on a host asks for the folder. The same
// Enter pressed twice does not send the file to the folder that is filled in.
func TestDoubleEnterSendsNothing(t *testing.T) {
	d := newDialogKeysOS(t)
	d.openSendHosts(session.Endpoint{Path: "/work/notes.md"}, "notes.md", []string{"alpha", "beta"})
	d.Update(tea.FocusMsg{})
	d.wait(time.Second)
	d.press(tea.KeyEnter, tea.KeyEnter)
	d.answer()
	if len(d.calls) > 0 {
		t.Errorf("two Enters ran %v", d.calls)
	}
	if !d.CopyDialogOpen() {
		t.Fatal("the question about the folder is not on the screen")
	}
	d.wait(time.Second)
	d.press('~', '/', 'x', tea.KeyEnter)
	d.answer()
	if len(d.calls) == 0 {
		t.Error("Enter after typing a folder sent nothing")
	}
}

// TestDoubleEnterDoesNotDeny: Deny asks for Enter again. A fast double Enter
// is one press for the person, so it does not deny.
func TestDoubleEnterDoesNotDeny(t *testing.T) {
	d := newDialogKeysOS(t)
	d.setPluginAsks([]session.PluginApprovalAsk{{ID: "dev.helper", Name: "Helper", Trust: "t"}})
	d.Update(tea.FocusMsg{})
	d.wait(time.Second)
	d.press(tea.KeyUp, tea.KeyEnter, tea.KeyEnter)
	if d.pluginApproval.busy {
		t.Fatal("a double Enter denied the plugin")
	}
	d.wait(time.Second)
	d.press(tea.KeyEnter)
	if !d.pluginApproval.busy {
		t.Error("the second Enter after a pause did not deny the plugin")
	}
}

// TestDoubleEscapeKeepsTheSecretAway: Escape cancels a secret and holds the
// next question of that pane for some seconds. A second Escape does not end
// that hold.
func TestDoubleEscapeKeepsTheSecretAway(t *testing.T) {
	d := newDialogKeysOS(t)
	d.askpass = askpassState{open: &session.AttentionItem{ID: "a", RequestID: "r", Window: "w1", Secret: &session.SecretAsk{Kind: "password"}}}
	d.SettleDialogForTest()
	d.press(tea.KeyEscape, tea.KeyEscape)
	if d.askpass.holdPane != "w1" || !d.askpass.holdUntil.After(time.Now()) {
		t.Errorf("the hold is %q until %v", d.askpass.holdPane, d.askpass.holdUntil)
	}
}

// TestEveryDialogIgnoresTheEnterThatOpenedIt: each dialog that a key or a
// message opens takes no Enter for half a second.
func TestEveryDialogIgnoresTheEnterThatOpenedIt(t *testing.T) {
	for _, c := range dialogCases() {
		if c.name == "secret" {
			continue
		}
		d := newDialogKeysOS(t)
		d.SessionName = "work"
		c.open(d.OS)
		d.dialogKeys = dialogKeys{}
		before := d.openOverlayKinds()
		renaming := d.Renaming()
		d.Update(tea.BlurMsg{})
		d.press(tea.KeyEnter)
		after := d.openOverlayKinds()
		for kind := range before {
			if !after[kind] {
				t.Errorf("%s: Enter answered %s at the moment it opened", c.name, kind)
			}
		}
		if renaming != d.Renaming() {
			t.Errorf("%s: Enter ended the rename at the moment it opened", c.name)
		}
		if len(d.cmds) > 0 {
			t.Errorf("%s: Enter ran a command at the moment the dialog opened", c.name)
		}
	}
}
