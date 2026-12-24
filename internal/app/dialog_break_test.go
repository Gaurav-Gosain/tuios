package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"tuios.dev/ui/token"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func setTestSize(m *OS, w, h int) {
	m.Width, m.Height = w, h
	m.EffectiveWidth, m.EffectiveHeight = w, h
}

// TestAWaitingDialogClosesAfterALongTime: when the reply to an answer never
// comes, Escape closes the dialog after 20 seconds, and not before.
func TestAWaitingDialogClosesAfterALongTime(t *testing.T) {
	type waitingCase struct {
		name string
		open func(d *dialogKeysOS)
		isUp func(m *OS) bool
	}
	cases := []waitingCase{
		{
			name: "upgrade_confirm",
			open: func(d *dialogKeysOS) {
				it := askItem("u1", "work", "w1", "No", "Yes")
				it.Upgrade = &session.UpgradeAsk{Version: "1.0", Binary: "/bin/tuios"}
				d.upgradeConfirm = upgradeConfirmState{open: &it, sent: true}
			},
			isUp: func(m *OS) bool { return m.UpgradeConfirmOpen() },
		},
		{
			name: "worktree_unlock",
			open: func(d *dialogKeysOS) {
				d.worktreeUnlock = worktreeUnlockState{open: true, session: "fix", branch: "fix", path: "/work/fix", stale: true, sent: true}
			},
			isUp: func(m *OS) bool { return m.WorktreeUnlockOpen() },
		},
		{
			name: "access",
			open: func(d *dialogKeysOS) {
				it := askItem("a1", "work", "w1", "No", "Yes")
				it.Access = &session.AccessAsk{Kind: session.AccessLead, Who: "shell", Wants: "lead"}
				d.access = accessState{open: true, item: it, sent: true}
			},
			isUp: func(m *OS) bool { return m.AccessOpen() },
		},
		{
			name: "askpass",
			open: func(d *dialogKeysOS) {
				for _, c := range ruleCases() {
					if c.name == "secret" {
						d.SetInboxVerbCaller(d.Inbox.call, func() string { return "nonce" })
						c.open(d)
						c.send(d)
					}
				}
			},
			isUp: func(m *OS) bool { return m.AskpassOpen() },
		},
		{
			name: "jump_ask",
			open: func(d *dialogKeysOS) {
				d.openJump()
				d.press(tea.KeyDown, tea.KeyEnter)
				if !d.jumpAsk.busy {
					t.Fatal("jumpAsk did not become busy")
				}
			},
			isUp: func(m *OS) bool { return m.JumpAskOpen() },
		},
		{
			name: "plugin_approval",
			open: func(d *dialogKeysOS) {
				d.setPluginAsks([]session.PluginApprovalAsk{{ID: "dev.helper", Name: "Helper", Trust: "t"}})
				d.Update(tea.FocusMsg{})
				d.wait(time.Second)
				d.pluginApproval.busy = true
			},
			isUp: func(m *OS) bool { return m.PluginApprovalOpen() },
		},
		{
			name: "env_approval",
			open: func(d *dialogKeysOS) {
				d.handleDirEnv(session.DirEnvPayload{Ask: &session.DirEnvAsk{Path: "/work/.tuios-env", Hash: "h1", Content: "FOO=1\n"}})
				d.Update(tea.FocusMsg{})
				d.wait(time.Second)
				d.envApproval.busy = true
			},
			isUp: func(m *OS) bool { return m.EnvApprovalOpen() },
		},
		{
			name: "copy_dialog",
			open: func(d *dialogKeysOS) {
				d.applyTransferRow(conflictRow(1), false)
				d.OpenTransfers()
				d.TransfersAnswer()
				d.Update(tea.FocusMsg{})
				d.wait(time.Second)
				d.press(tea.KeyEnter)
				if !d.transfers.dialog.sent {
					t.Fatal("copy dialog did not become sent")
				}
			},
			isUp: func(m *OS) bool { return m.CopyDialogOpen() },
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := newDialogKeysOS(t)
			c.open(d)
			d.Update(tea.FocusMsg{})
			d.wait(5 * time.Second)
			d.press(tea.KeyEscape)
			if !c.isUp(d.OS) {
				t.Errorf("%s: Escape closed waiting dialog after only 5s", c.name)
			}
			d.wait(20 * time.Second)
			d.press(tea.KeyEscape)
			if c.isUp(d.OS) {
				t.Errorf("%s stayed open after 25 seconds and Escape", c.name)
			}
		})
	}
}

// TestALetterWhileADialogWaits: a letter pressed right after Enter, or while
// the answer is on its way, is not kept from the pane, and Enter still is.
func TestALetterWhileADialogWaits(t *testing.T) {
	t.Run("sync_close_enter_then_letter_passes", func(t *testing.T) {
		d := newDialogKeysOS(t)
		d.openJump()
		d.press(tea.KeyEnter)
		if d.JumpAskOpen() {
			t.Fatal("expected JumpAsk closed")
		}
		if d.DialogTakesKey("enter", false) {
			t.Errorf("second Enter at 0ms should be held")
		}
		if !d.DialogTakesKey("a", false) {
			t.Errorf("normal letter 'a' right after Enter was blocked")
		}
	})

	t.Run("async_sent_letter_while_waiting_clobbers_used", func(t *testing.T) {
		d := newDialogKeysOS(t)
		d.SetSessionSwitchHookForTest(func(string, string) error { return nil })
		d.openJump()

		d.press(tea.KeyDown, tea.KeyEnter)
		if !d.JumpAskOpen() || !d.jumpAsk.busy {
			t.Fatal("expected JumpAsk busy")
		}
		d.press('a')
		d.answer()
		if d.JumpAskOpen() {
			t.Fatal("expected JumpAsk closed after answer")
		}
		if !d.DialogTakesKey("a", false) {
			t.Errorf("'a' pressed while waiting caused 'a' to be kept from the pane for 500ms after dialog closed (d.used=%q)", d.dialogKeys.used)
		}
		d2 := newDialogKeysOS(t)
		d2.SetSessionSwitchHookForTest(func(string, string) error { return nil })
		openHarmlessQuit(d2.OS)
		d2.openJump()
		d2.press(tea.KeyDown, tea.KeyEnter)
		d2.press('a')
		d2.answer()
		d2.press(tea.KeyEnter)
		if !d2.ShowQuitMenu {
			t.Errorf("pressing 'a' while waiting clobbered d.used='enter', so Enter after close got through and closed QuitMenu below")
		}
	})
}

// TestAHeldKeyAnswersNoDialog: the repeats of a held Enter or Escape answer no
// next question and close no panel below.
func TestAHeldKeyAnswersNoDialog(t *testing.T) {
	t.Run("held_enter_on_send_host_confirms_send_dir", func(t *testing.T) {
		d := newDialogKeysOS(t)
		d.openSendHosts(session.Endpoint{Path: "/work/notes.md"}, "notes.md", []string{"alpha", "beta"})
		d.Update(tea.FocusMsg{})
		d.wait(time.Second)

		d.press(tea.KeyEnter)
		if !d.CopyDialogOpen() || d.transfers.dialog.kind != copyDialogSendDir {
			t.Fatal("expected Send to folder open")
		}
		for i := 0; i < 15; i++ {
			d.wait(40 * time.Millisecond)
			msg := tea.KeyPressMsg{Code: tea.KeyEnter, IsRepeat: true}
			if _, cmd := fuzzInput(msg, d.OS); cmd != nil {
				d.cmds = append(d.cmds, cmd)
			}
		}
		d.answer()
		if len(d.calls) > 0 {
			t.Errorf("holding Enter for 600ms auto-confirmed Send to folder and ran %v", d.calls)
		}
	})

	t.Run("held_enter_on_plugin_deny", func(t *testing.T) {
		d := newDialogKeysOS(t)
		d.setPluginAsks([]session.PluginApprovalAsk{{ID: "dev.helper", Name: "Helper", Trust: "t"}})
		d.Update(tea.FocusMsg{})
		d.wait(time.Second)

		d.press(tea.KeyUp, tea.KeyEnter)
		if !d.pluginApproval.denyArmed {
			t.Fatal("expected denyArmed")
		}
		for i := 0; i < 15; i++ {
			d.wait(40 * time.Millisecond)
			msg := tea.KeyPressMsg{Code: tea.KeyEnter, IsRepeat: true}
			_, _ = fuzzInput(msg, d.OS)
		}
		if d.pluginApproval.busy {
			t.Errorf("holding Enter for 600ms auto-denied the plugin")
		}
	})

	t.Run("held_esc_repeat_closes_overlay_below", func(t *testing.T) {
		d := newDialogKeysOS(t)
		openHarmlessQuit(d.OS)
		d.openJump()
		d.press(tea.KeyEscape)
		if d.JumpAskOpen() || !d.ShowQuitMenu {
			t.Fatal("expected JumpAsk closed and QuitMenu open")
		}
		d.wait(40 * time.Millisecond)
		_, _ = fuzzInput(tea.KeyPressMsg{Code: tea.KeyEscape, IsRepeat: true}, d.OS)
		if !d.ShowQuitMenu {
			t.Errorf("held Esc repeat (IsRepeat=true at 40ms) closed QuitMenu below")
		}
	})
}

// TestTypingWhenADialogOpens: text for a pane answers no dialog that opens
// while the person types.
func TestTypingWhenADialogOpens(t *testing.T) {
	t.Run("env_approval_letter_a_approves_while_typing", func(t *testing.T) {
		d := newDialogKeysOS(t)
		called := ""
		prev := envCaller
		envCaller = func(verb string, params map[string]any) error {
			called = verb
			return nil
		}
		t.Cleanup(func() { envCaller = prev })

		d.handleDirEnv(session.DirEnvPayload{Ask: &session.DirEnvAsk{Path: "/work/.tuios-env", Hash: "h1", Content: "FOO=1\n"}})
		d.Update(tea.FocusMsg{})
		for _, ch := range []rune{'g', 'i', 't', ' ', 's', 't', 'a'} {
			d.wait(100 * time.Millisecond)
			d.press(ch)
		}
		d.answer()
		if called == "env-approve" {
			t.Errorf("continuous typing ('git sta') approved .tuios-env via letter 'a'")
		}
	})

	t.Run("upgrade_confirm_letter_n_rejects_while_typing", func(t *testing.T) {
		d := newDialogKeysOS(t)
		var answered []string
		d.SetInboxVerbCaller(func(verb string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
			if ans, ok := p["answer"].(string); ok {
				answered = append(answered, ans)
			}
			return json.RawMessage(`{"applied":true}`), nil
		}, func() string { return "nonce" })
		it := askItem("u1", "work", "w1", "No", "Yes")
		it.Upgrade = &session.UpgradeAsk{Version: "1.0", Binary: "/bin/tuios"}
		d.upgradeConfirm = upgradeConfirmState{open: &it}
		d.Update(tea.FocusMsg{})
		d.press('n')
		d.answer()
		if len(answered) > 0 {
			t.Errorf("typing 'n' immediately answered UpgradeConfirm with %v", answered)
		}
	})
}

// TestClicksAroundADialog: a click behind a dialog that waits does nothing, and
// a double click on Deny is one press.
func TestClicksAroundADialog(t *testing.T) {
	t.Run("click_underlying_copies_panel_while_conflict_dialog_is_sent", func(t *testing.T) {
		d := newDialogKeysOS(t)
		setTestSize(d.OS, 100, 30)
		d.applyTransferRow(conflictRow(1), false)
		d.OpenTransfers()
		d.TransfersAnswer()
		d.Update(tea.FocusMsg{})
		d.wait(time.Second)
		_ = d.composeView()

		dlgHit, ok := d.overlayHitByKind(overlayKindCopyDialog)
		if !ok || len(dlgHit.Rows) == 0 {
			t.Fatalf("missing copyDialog overlay hit: ok=%v", ok)
		}
		_, cmd := d.OverlayMouseClick(dlgHit.OriginX+dlgHit.Rows[0].Rect.X0+2, dlgHit.OriginY+dlgHit.Rows[0].Rect.Y0, false)
		if cmd != nil {
			d.cmds = append(d.cmds, cmd)
		}
		if d.transfers.dialog == nil || !d.transfers.dialog.sent {
			t.Fatal("expected copyDialog.sent == true after clicking Skip")
		}
		_ = d.composeView()

		trHit, ok := d.overlayHitByKind(overlayKindTransfers)
		if !ok || len(trHit.Rows) == 0 {
			t.Fatalf("missing transfers overlay hit: ok=%v", ok)
		}
		clickX, clickY := -1, trHit.OriginY+trHit.Rows[0].Rect.Y0
		for x := trHit.OriginX + trHit.Rows[0].Rect.X0 + 1; x < trHit.OriginX+trHit.Rows[0].Rect.X1; x++ {
			if h, ok := d.overlayHitAt(x, clickY); ok && h.Kind == overlayKindTransfers {
				clickX = x
				break
			}
		}
		if clickX < 0 {
			t.Skip("transfers row completely covered by copyDialog at 100x30")
		}
		d.OverlayMouseClick(clickX, clickY, false)
		if d.transfers.dialog != nil && !d.transfers.dialog.sent {
			t.Errorf("clicking Transfers panel behind waiting File-is-there dialog replaced it with a fresh sent=false dialog, allowing duplicate transfer-answer")
		}
	})

	t.Run("click_underlying_quit_menu_while_jump_ask_is_busy", func(t *testing.T) {
		d := newDialogKeysOS(t)
		setTestSize(d.OS, 100, 30)
		d.OpenQuitMenu()
		d.openJump()
		d.press(tea.KeyDown, tea.KeyEnter)
		if !d.jumpAsk.busy {
			t.Fatal("expected jumpAsk busy")
		}
		_ = d.composeView()
		qHit, ok := d.overlayHitByKind("quit")
		if !ok || len(qHit.Rows) == 0 {
			t.Log("quit menu not in OverlayHits")
			return
		}
		clickX, clickY := -1, -1
		for _, r := range qHit.Rows {
			y := qHit.OriginY + r.Rect.Y0
			for x := qHit.OriginX + r.Rect.X0 + 1; x < qHit.OriginX+r.Rect.X1; x++ {
				if h, ok := d.overlayHitAt(x, y); ok && h.Kind == "quit" {
					clickX, clickY = x, y
					break
				}
			}
			if clickX >= 0 {
				break
			}
		}
		if clickX < 0 {
			t.Log("quit menu fully covered by jumpAsk at 100x30")
			return
		}
		d.OverlayMouseClick(clickX, clickY, false)
		if !d.ShowQuitMenu || d.QuitRequested {
			t.Errorf("clicking QuitMenu behind busy JumpAsk activated QuitMenu (ShowQuitMenu=%v, QuitRequested=%v)", d.ShowQuitMenu, d.QuitRequested)
		}
	})

	t.Run("double_click_plugin_deny_in_0ms", func(t *testing.T) {
		d := newDialogKeysOS(t)
		setTestSize(d.OS, 100, 30)
		d.setPluginAsks([]session.PluginApprovalAsk{{ID: "dev.helper", Name: "Helper", Trust: "t"}})
		d.Update(tea.FocusMsg{})
		d.wait(time.Second)
		_ = d.composeView()
		hit, ok := d.overlayHitByKind(overlayKindPluginApproval)
		if !ok || len(hit.Rows) <= pluginRowDeny {
			t.Fatalf("missing pluginApproval hit")
		}
		r := hit.Rows[pluginRowDeny].Rect
		x, y := hit.OriginX+r.X0+2, hit.OriginY+r.Y0
		d.OverlayMouseClick(x, y, false)
		d.OverlayMouseClick(x, y, false)
		if d.pluginApproval.busy {
			t.Errorf("two clicks 0ms apart on Deny immediately denied the plugin (mouse bypasses dialogKeyHold)")
		}
	})
}

// TestAnotherClientAnswersTheFile: another client answers the first file, so
// the dialog asks about the next one. The Enter that was on its way does not
// answer it.
func TestAnotherClientAnswersTheFile(t *testing.T) {
	d := newDialogKeysOS(t)
	d.applyTransferRow(conflictRow(2), false)
	d.OpenTransfers()
	d.TransfersAnswer()
	d.Update(tea.FocusMsg{})
	d.wait(time.Second)

	row := conflictRow(1)
	row.Conflicts[0].Rel = "todo.md"
	d.applyTransferRow(row, false)
	d.Update(tea.FocusMsg{})
	if !d.CopyDialogOpen() {
		t.Fatal("the question about the next file is not on the screen")
	}
	d.wait(10 * time.Millisecond)
	d.press(tea.KeyEnter)
	d.answer()
	if len(d.calls) > 0 {
		t.Errorf("Enter answered the next file: %v", d.calls)
	}
}

// TestDialogsFitSmallScreens: from 40x9 to 100x30 and in each look, a dialog
// stays on the screen with its title, its answers and Escape, and each answer
// is where a click finds it.
func TestDialogsFitSmallScreens(t *testing.T) {
	sizes := [][2]int{{40, 9}, {40, 10}, {40, 11}, {40, 12}, {60, 15}, {80, 24}, {100, 30}}

	extraCases := []dialogCase{
		{
			name: "upgrade-confirm", title: "Upgrade the daemon?",
			open: func(m *OS) {
				it := askItem("u1", "work", "w1", "No", "Yes")
				it.Upgrade = &session.UpgradeAsk{Version: "2.0.0", Binary: "/usr/local/bin/tuios"}
				m.upgradeConfirm = upgradeConfirmState{open: &it}
			},
			answers: []string{"No", "Yes"},
			start:   "No",
		},
		{
			name: "plugin-confirm", title: "Install the plugin Helper?",
			open: func(m *OS) {
				it := askItem("p1", "work", "w1", "No", "Yes")
				it.Plugin = &session.PluginTrustAsk{Change: "install", PluginApprovalAsk: helperAsk()}
				m.upgradeConfirm = upgradeConfirmState{open: &it}
			},
			answers: []string{"No", "Yes"},
			start:   "No",
		},
		{
			name: "access-lead", title: "Let shell lead?",
			open: func(m *OS) {
				it := askItem("a1", "work", "w1", "No", "Yes")
				it.Summary = "Let shell lead?"
				it.Access = &session.AccessAsk{
					Kind: session.AccessLead, Who: "shell", Wants: "lead",
					Meaning: []string{"This pane wants to act as lead."},
				}
				m.access = accessState{open: true, item: it}
			},
			answers: []string{"No", "Yes"},
			start:   "No",
		},
		{
			name: "daemon-restart-reading", title: "Restart the daemon",
			open: func(m *OS) {
				m.restart.phase = restartReading
			},
			answers: []string{"Cancel"},
			start:   "Cancel",
		},
		{
			name: "daemon-restart-confirm", title: "Restart the daemon",
			open: func(m *OS) {
				m.restart.phase = restartConfirm
				m.restart.list.Cursor = RestartRowCancel
			},
			answers: []string{"Restart the daemon", "Cancel"},
			start:   "Cancel",
		},
	}

	allCases := append(dialogCases(), extraCases...)
	origLook := chromekit.CurrentLook()
	t.Cleanup(func() { chromekit.SetLook(origLook) })

	for _, lk := range token.Looks {
		chromekit.SetLook(lk)
		for _, sz := range sizes {
			for _, c := range allCases {
				m, lines := dialogScreen(t, sz[0], sz[1], c)
				if len(lines) != sz[1] {
					t.Errorf("%s %s %v: screen has %d rows, want %d", lk.Name, c.name, sz, len(lines), sz[1])
				}
				for _, h := range m.OverlayHits {
					if h.OriginY < 0 || h.OriginY+h.Geo.Height > sz[1] {
						t.Errorf("%s %s at %v: overlay %q OriginY=%d Height=%d exceeds screen height %d\n%s",
							lk.Name, c.name, sz, h.Kind, h.OriginY, h.Geo.Height, sz[1], strings.Join(lines, "\n"))
					}
					for _, r := range h.Rows {
						absY := h.OriginY + r.Rect.Y0
						if absY < 0 || absY >= sz[1] {
							t.Errorf("%s %s at %v: hit row %d absY=%d out of [0,%d)", lk.Name, c.name, sz, r.Idx, absY, sz[1])
						} else if r.Idx >= 0 && r.Idx < len(c.answers) && c.name != "env-approval" && c.name != "upgrade-offer" {
							if !strings.Contains(lines[absY], c.answers[r.Idx]) && c.name != "daemon-restart-reading" && c.name != "daemon-restart-confirm" {
								t.Errorf("%s %s at %v: hit row %d at Y=%d has %q, does not contain %q",
									lk.Name, c.name, sz, r.Idx, absY, lines[absY], c.answers[r.Idx])
							}
						}
					}
				}
				text := strings.Join(lines, "\n")
				if lineWith(lines, c.title) < 0 {
					t.Errorf("%s %s at %v: title %q is not on the screen\n%s", lk.Name, c.name, sz, c.title, text)
				}
				for _, a := range c.answers {
					if lineWith(lines, a) < 0 {
						t.Errorf("%s %s at %v: answer %q is not on the screen\n%s", lk.Name, c.name, sz, a, text)
					}
				}
				if lineWith(lines, "esc ") < 0 {
					t.Errorf("%s %s at %v: esc hint is not on the screen\n%s", lk.Name, c.name, sz, text)
				}
			}
		}
	}
}
