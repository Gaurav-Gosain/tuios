package app

import (
	"encoding/json"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func (d *dialogKeysOS) enterHint(c ruleCase) (x, y int, ok bool) {
	d.t.Helper()
	h, _ := d.overlayHitByKind(c.hitKind())
	for _, r := range h.Geo.Hints {
		if !r.Empty() && (r.Key == dialogKeyEnter || r.Key == overlay.EnterGlyph) {
			return h.OriginX + r.X1 - 1, h.OriginY + r.Y0, true
		}
	}
	return 0, 0, false
}

// TestAClickOnAHintWaitsAsItsKeyDoes presses Enter, or clicks its hint, at the
// same moments after a dialog opens. A press that comes too early starts the
// wait again, whichever way it was made.
func TestAClickOnAHintWaitsAsItsKeyDoes(t *testing.T) {
	for _, c := range ruleCases() {
		t.Run(c.name, func(t *testing.T) {
			run := func(click bool, gaps ...time.Duration) (string, bool) {
				d := openRule(t, c)
				d.screen()
				x, y, ok := d.enterHint(c)
				if !ok {
					return "", false
				}
				for _, gap := range gaps {
					d.wait(gap)
					if click {
						d.click(x, y)
					} else {
						d.press(tea.KeyEnter)
					}
				}
				return d.state(), true
			}
			for _, gaps := range [][]time.Duration{
				{0}, {400 * time.Millisecond}, {600 * time.Millisecond},
				{400 * time.Millisecond, 160 * time.Millisecond},
				{400 * time.Millisecond, 160 * time.Millisecond, 400 * time.Millisecond},
				{400 * time.Millisecond, 600 * time.Millisecond},
				{600 * time.Millisecond, 20 * time.Millisecond},
			} {
				key, _ := run(false, gaps...)
				if click, ok := run(true, gaps...); ok && click != key {
					t.Errorf("after %v the click on the hint differs from Enter\nkey   %s\nclick %s", gaps, key, click)
				}
			}
		})
	}
}

// TestADoubleClickThatOpensADialogDoesNotAnswerIt: the second click lands on
// the Enter hint of the dialog that the first one opened.
func TestADoubleClickThatOpensADialogDoesNotAnswerIt(t *testing.T) {
	for _, c := range ruleCases() {
		if c.name != "close session" && c.name != "delete a file" {
			continue
		}
		drawn := openRule(t, c)
		drawn.screen()
		x, y, ok := drawn.enterHint(c)
		if !ok {
			t.Fatalf("%s: no Enter hint", c.name)
		}
		d := newDialogKeysOS(t)
		d.OverlayStack()
		d.DialogTakesClick(x, y)
		c.open(d)
		d.DialogClickDone()
		d.screen()
		before := d.state()
		d.wait(200 * time.Millisecond)
		d.click(x, y)
		if d.state() != before {
			t.Errorf("%s: the second click of a double click answered the dialog", c.name)
		}
		d.wait(time.Second)
		d.click(x, y)
		if d.state() == before {
			t.Errorf("%s: a click after a pause does nothing", c.name)
		}
	}
}

// TestAClickAnswersTheQuestionThatWasDrawn replaces a question with another of
// the same kind. Until the new one is on the screen, a click on the old one
// answers nothing.
func TestAClickAnswersTheQuestionThatWasDrawn(t *testing.T) {
	for _, c := range ruleCases() {
		if c.name != "access" && c.name != "plugin change" {
			continue
		}
		for _, on := range []string{"hint", "row"} {
			if on == "row" && c.name != "access" {
				continue
			}
			for _, redrawn := range []bool{false, true} {
				d := openRule(t, c)
				asked := ""
				d.SetInboxVerbCaller(func(v string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
					if v == "answer-ask" {
						asked, _ = p["request_id"].(string)
					}
					return json.RawMessage(`{"applied":true}`), nil
				}, func() string { return "nonce" })
				d.wait(time.Second)
				at := func() (int, int) {
					if on == "row" {
						r := d.rows(c)[0]
						return r[0], r[1]
					}
					d.screen()
					x, y, _ := d.enterHint(c)
					return x, y
				}
				x, y := at()
				if c.name == "access" {
					d.CloseAccess()
					d.Inbox.Items = []session.AttentionItem{accessAskItem("2", "editor", "start the editor")}
					d.OpenAccess("2")
				} else {
					it := askItem("2", "work", "w2", "No", "Yes")
					it.Plugin = &session.PluginTrustAsk{Change: "install", PluginApprovalAsk: helperAsk()}
					d.upgradeConfirm = upgradeConfirmState{open: &it}
				}
				d.Update(tea.FocusMsg{})
				d.wait(600 * time.Millisecond)
				if redrawn {
					x, y = at()
				}
				d.click(x, y)
				for _, cmd := range d.cmds {
					cmd()
				}
				if got := asked != ""; got != redrawn {
					t.Errorf("%s, %s, redrawn %v: the click answered %q", c.name, on, redrawn, asked)
				}
			}
		}
	}
}

// TestSpaceTypesAsBefore: a space with its text types one in every field, with
// or without a modifier. Without text, a name and a prompt take the plain key as
// a space, and a password and the word that approves a plugin do not.
func TestSpaceTypesAsBefore(t *testing.T) {
	for _, c := range ruleCases() {
		byKey := c.name == "rename" || c.name == "prompt with a field"
		if !byKey && c.name != "secret" && c.name != "plugin" {
			continue
		}
		for _, mod := range []tea.KeyMod{0, tea.ModCapsLock, tea.ModShift, tea.ModAlt, tea.ModCtrl} {
			plain := mod&^tea.ModCapsLock == 0
			if !byKey && !plain {
				continue
			}
			for _, text := range []string{"", " "} {
				send := func(press bool) string {
					d := openRule(t, c)
					d.wait(time.Second)
					if d.Renaming() {
						d.SetRenameText("notes")
					}
					if press {
						fuzzInput(tea.KeyPressMsg{Code: tea.KeySpace, Mod: mod, Text: text}, d.OS)
					}
					return d.state()
				}
				want := text != "" || byKey && plain
				if typed := send(true) != send(false); typed != want {
					t.Errorf("%s: space with mod %v and text %q typed: %v, want %v", c.name, mod, text, typed, want)
				}
			}
		}
	}
}
