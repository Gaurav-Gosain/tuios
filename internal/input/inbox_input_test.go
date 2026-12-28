package input

import (
	"encoding/json"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

func inboxInputOS(t *testing.T) *app.OS {
	t.Helper()
	o := twoPaneWM(t)
	o.Inbox.Live = true
	o.Inbox.Items = []session.AttentionItem{
		{ID: "2", Kind: session.AttentionApproval, Session: "local", Window: "b", Since: 20},
		{ID: "1", Kind: session.AttentionQuestion, Session: "local", Window: "a", Since: 10},
	}
	return o
}

func leader(o *app.OS, key tea.KeyPressMsg) *app.OS {
	o, _ = HandleKeyPress(tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl}, o)
	o, _ = HandleKeyPress(key, o)
	return o
}

// TestLeaderOWalksWhatIsWaiting: o goes to the oldest item needing you, and
// because the prefix stays armed, o again goes to the next.
func TestLeaderOWalksWhatIsWaiting(t *testing.T) {
	o := inboxInputOS(t)
	o.FocusWindow(0)
	o = leader(o, press("o"))
	if w := o.GetFocusedWindow(); w == nil || w.ID != "b" {
		t.Fatalf("leader, o focused %v, want b (the approval groups first)", w)
	}
	if !o.PrefixRepeatLive() {
		t.Fatal("the prefix did not stay armed after o")
	}
	o, _ = HandleKeyPress(press("o"), o)
	if w := o.GetFocusedWindow(); w == nil || w.ID != "a" {
		t.Errorf("a second o focused %v, want a", w)
	}
}

// TestInboxKeysAreRebindable: the Inbox's keys come from [keybindings.inbox]
// and the mailbox's from [keybindings.mail], like every other key. They were
// literals in this file, so KEYBINDINGS.md's "every binding is rebindable"
// was not true of them.
func TestInboxKeysAreRebindable(t *testing.T) {
	o := osWithBindings(t, func(k *config.KeybindingsConfig) {
		k.Inbox[config.ActionInboxFilter] = []string{"x"}
		k.Mail[config.ActionMailFocusPane] = []string{"p"}
	})
	o.Width, o.Height = 120, 40
	o.Windows = []*terminal.Window{{ID: "a", Width: 60, Height: 40, Workspace: o.CurrentWorkspace}}
	o.Inbox.Live = true
	o.Inbox.Items = []session.AttentionItem{{ID: "1", Kind: session.AttentionApproval, Session: "local", Window: "a", Since: 1}}
	o.OpenInbox("")

	o, _ = HandleKeyPress(press("f"), o)
	if o.CockpitNeedsOnly() {
		t.Error("f still steps the filter after it was rebound")
	}
	o, _ = HandleKeyPress(press("x"), o)
	if !o.CockpitNeedsOnly() {
		t.Error("x, the rebound filter key, did nothing")
	}
	if got := o.KeybindRegistry.GetInboxKeys(config.ActionMailFocusPane); len(got) != 1 || got[0] != "p" {
		t.Errorf("the mailbox's focus key reads back as %v", got)
	}
}

func TestInboxKeepDraftKey(t *testing.T) {
	o := reachInboxDraftOS(t)
	called := false
	o.SetInboxVerbCaller(func(verb string, params map[string]any, _ time.Duration) (json.RawMessage, error) {
		if verb != "keep-draft" || params["id"] != "1" || params["human_nonce"] != "attached" {
			t.Fatal(verb, params)
		}
		called = true
		return nil, nil
	}, func() string { return "attached" })
	pressRun(t, o, "ctrl+k")
	if !called {
		t.Fatal("Ctrl+K did not keep the draft")
	}
}

func reachEndedOS(t *testing.T) *app.OS { return endedKeyOS(t, "-") }

func endedKeyOS(t *testing.T, key string) *app.OS {
	t.Helper()
	o := osWithBindings(t, func(k *config.KeybindingsConfig) {
		if key != "-" {
			k.Inbox[config.ActionInboxClearEnded] = []string{key}
		}
	})
	o.Width, o.Height = 120, 40
	run := session.AgentRunID("lead", "codex", "conversation")
	o.DaemonClient = session.NewTUIClient()
	o.DaemonClient.UpdateSessionCache([]session.SessionInfo{{Name: "other", Windows: []session.WindowSummary{{ID: "lead", AgentRun: run}}}})
	o.Inbox.Live = true
	o.Inbox.Items = []session.AttentionItem{{ID: "7", Kind: session.AttentionResume, Session: "local", Window: "child", AgentSessionID: "child-id", LeadRun: run, Ended: "it ended with exit status 1", Since: 1}}
	o.OpenInbox("")
	o.CockpitSync()
	return o
}

func TestEndedKeyHidesAndRestoresTheRow(t *testing.T) {
	for _, key := range []string{"-", "~"} {
		o := endedKeyOS(t, key)
		if got := o.KeybindRegistry.Action(config.TableInbox, "D"); got != config.ActionInboxSettle {
			t.Fatal("settle changed", got)
		}
		if got := o.KeybindRegistry.Action(config.TableInbox, "d"); got != config.ActionInboxDismiss {
			t.Fatal("dismiss changed", got)
		}
		if o.Inbox.SelectedID != "7" {
			t.Fatal("missing offer", o.Inbox.SelectedID)
		}
		if key != "-" {
			o, _ = HandleKeyPress(press("-"), o)
			if o.Inbox.SelectedID != "7" {
				t.Fatal("old key still active")
			}
		}
		o, _ = HandleKeyPress(press(key), o)
		o.CockpitSync()
		if o.Inbox.SelectedID != "" || len(o.Inbox.Items) != 1 {
			t.Fatal("clear", key, o.Inbox.SelectedID)
		}
		o, _ = HandleKeyPress(press("u"), o)
		o.CockpitSync()
		if o.Inbox.SelectedID != "7" {
			t.Fatal("undo", o.Inbox.SelectedID)
		}
	}
}
