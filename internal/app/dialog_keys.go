package app

import (
	"slices"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
)

const (
	dialogKeyHold    = pluginApprovalSettle
	dialogWaitEscape = 20 * time.Second
	dialogKeyEnter   = "enter"
	dialogKeyEscape  = "esc"
)

type dialogID struct {
	kind   string
	id     string
	step   int
	typing bool
	sent   bool
}

type dialogKeys struct {
	now       dialogID
	since     time.Time
	typed     bool
	used      string
	usedUntil time.Time
}

func (m *OS) dialogNow() dialogID {
	switch {
	case m.UpgradeConfirmOpen():
		return dialogID{kind: overlayKindUpgradeConfirm, id: m.upgradeConfirm.open.ID, sent: m.upgradeConfirm.sent}
	case m.WorktreeUnlockOpen():
		u := &m.worktreeUnlock
		id := dialogID{kind: overlayKindWorktreeUnlock, id: u.session, sent: u.sent}
		if u.second {
			id.step = 1
		}
		return id
	case m.AskpassOpen():
		return dialogID{kind: overlayKindAskpass, id: m.askpass.open.ID, typing: true, sent: m.askpass.sent}
	case m.AccessOpen():
		return dialogID{kind: overlayKindAccess, id: m.access.item.ID, sent: m.access.sent}
	case m.TaskCaptureOpen(), m.MachineSheetOpen(), m.PromptOpen():
		return dialogID{}
	case m.JumpAskOnTop():
		return m.jumpDialogID()
	case m.ShowSessionClose:
		return dialogID{kind: "sessionclose"}
	case m.DaemonRestartOpen():
		return dialogID{kind: overlayKindRestart, step: int(m.restart.phase)}
	case m.UpgradeOfferOpen():
		return dialogID{kind: overlayKindUpgradeOffer, step: int(m.upgradeOffer.phase)}
	case m.HintsOpen(), m.PaneLabelsOpen():
		return dialogID{}
	case m.ShowQuitMenu:
		return dialogID{kind: "quit"}
	case m.ContextMenuActive(), m.PathPickerOpen(), m.Menu != "" && m.menuOrigin.Set, m.ReviewOpen(), m.ShowAccentPicker:
		return dialogID{}
	case m.Renaming():
		return dialogID{kind: "rename", typing: true}
	case m.FilePromptOpen():
		return dialogID{kind: "filedialog", id: m.filePrompt.Target, step: int(m.filePrompt.Kind), typing: m.filePromptTyping()}
	case m.WorktreePromptOpen():
		return dialogID{kind: "worktreeprompt", typing: true}
	case m.PluginApprovalOpen():
		p := &m.pluginApproval
		id := dialogID{kind: overlayKindPluginApproval, id: p.open.ID, sent: p.busy}
		if p.denyArmed {
			id.step = 1
		}
		return id
	case m.EnvApprovalOpen():
		return dialogID{kind: overlayKindEnvApproval, id: m.envApproval.open.Path, sent: m.envApproval.busy}
	case m.IntegrationAskOpen():
		return dialogID{kind: overlayKindIntegrationAsk}
	case m.SimpleAskOpen():
		return dialogID{kind: overlayKindSimpleAsk}
	case m.JumpAskOpen():
		return m.jumpDialogID()
	case m.CopyDialogOpen():
		d := m.transfers.dialog
		id := dialogID{kind: overlayKindCopyDialog, id: d.row.ID, step: int(d.kind), typing: d.kind == copyDialogSendDir, sent: d.sent}
		if len(d.row.Conflicts) > 0 {
			id.id = d.row.Conflicts[0].Rel
		}
		return id
	}
	return dialogID{}
}

func (m *OS) jumpDialogID() dialogID {
	return dialogID{kind: overlayKindJumpAsk, step: int(m.jumpAskGen), sent: m.jumpAsk.busy}
}

func (m *OS) dialogSent(kind string) bool {
	id := m.dialogNow()
	return id.sent && id.kind == kind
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

func (m *OS) noteDialog() {
	d := &m.dialogKeys
	id := m.dialogNow()
	if id == d.now {
		return
	}
	at := pluginApprovalNow()
	if d.now.sent && d.used != "" {
		d.usedUntil = at.Add(dialogKeyHold)
	}
	d.now, d.since, d.typed = id, at, false
}

func (m *OS) escapeStaysOffPane() bool {
	return m.OverlayOwnsKeyboard() && !m.SidebarSessionFocused()
}

// DialogTakesKey reports whether key may go on to the dialog that is open, or
// to the screen when none is. It holds the one rule for every dialog:
//
//   - A key that closed or answered a dialog is used up. The same key does
//     nothing for half a second. Escape may close what is open below at once,
//     and is kept only from the pane.
//   - A dialog that sent its answer takes no key and passes none on. Only when
//     no reply comes for a long time does Escape work again.
//   - A dialog that opened, or that shows its next question, ignores Enter for
//     half a second. A field ends that as soon as the person types in it.
//
// A key from a script or from another machine does not repeat by accident, so
// the rule leaves it alone.
func (m *OS) DialogTakesKey(key string) bool {
	if m.ProcessingRemoteKeys || m.pressingTapeKeys {
		return true
	}
	d := &m.dialogKeys
	if id := m.dialogNow(); id != d.now {
		d.now, d.since, d.typed = id, time.Time{}, false
	}
	if d.now.sent {
		d.used = key
		return key == dialogKeyEscape && pluginApprovalNow().Sub(d.since) >= dialogWaitEscape
	}
	if d.used != "" {
		if d.used == key && pluginApprovalNow().Before(d.usedUntil) {
			if key != dialogKeyEscape || !m.escapeStaysOffPane() {
				return false
			}
		} else {
			d.used = ""
		}
	}
	if d.now.kind == "" {
		return true
	}
	if d.now.typing {
		d.typed = d.typed || key != dialogKeyEnter
		return d.typed || pluginApprovalNow().Sub(d.since) >= dialogKeyHold
	}
	return key != dialogKeyEnter && key != "space" || pluginApprovalNow().Sub(d.since) >= dialogKeyHold
}

// DialogKeyDone records what key did to the dialog that took it.
func (m *OS) DialogKeyDone(key string) {
	if m.ProcessingRemoteKeys || m.pressingTapeKeys {
		return
	}
	d := &m.dialogKeys
	before := d.now
	m.noteDialog()
	if before.kind == "" || before == d.now {
		return
	}
	if key == dialogKeyEnter || key == dialogKeyEscape || before.kind != d.now.kind || d.now.sent {
		d.used, d.usedUntil = key, pluginApprovalNow().Add(dialogKeyHold)
	}
}
