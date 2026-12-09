package app

import (
	"image/color"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/worktree"
)

const overlayKindWorktreeUnlock = "worktreeunlock"

const worktreeUnlockWidth = 62

type worktreeUnlockState struct {
	open     bool
	session  string
	branch   string
	path     string
	reason   string
	stale    bool
	second   bool
	selected int
	sent     bool
}

type worktreeUnlockedMsg struct {
	Path string
	Err  error
}

// WorktreeUnlockOpen reports whether the dialog owns the keyboard.
func (m *OS) WorktreeUnlockOpen() bool { return m.worktreeUnlock.open }

// OpenWorktreeUnlock opens the dialog on the worktree of a session. It does
// nothing when git does not hold that worktree locked.
func (m *OS) OpenWorktreeUnlock(sessionName string) {
	if sessionName == "" {
		sessionName = m.SessionName
	}
	info := m.sessionDeletableWorktree(sessionName)
	if info == nil || !info.Locked {
		return
	}
	m.worktreeUnlock = worktreeUnlockState{
		open:    true,
		session: sessionName,
		branch:  info.Branch,
		path:    info.Path,
		reason:  info.LockReason,
		stale:   info.LockStale,
	}
}

func (m *OS) sessionLockedWorktree(name string) bool {
	info := m.sessionDeletableWorktree(name)
	return info != nil && info.Locked
}

func (m *OS) closeWorktreeUnlock() { m.worktreeUnlock = worktreeUnlockState{} }

// WorktreeUnlockKey handles a key while the dialog is open. Down moves to
// Yes, any other key back to No, and Enter chooses.
func (m *OS) WorktreeUnlockKey(key string) tea.Cmd {
	st := &m.worktreeUnlock
	if !st.open || st.sent {
		return nil
	}
	switch key {
	case "down", "right", "tab":
		st.selected = 1
	case "enter":
		return m.worktreeUnlockAnswer(st.selected)
	case "esc", "n", "q":
		m.closeWorktreeUnlock()
	default:
		st.selected = 0
	}
	return nil
}

func (m *OS) worktreeUnlockAnswer(idx int) tea.Cmd {
	st := &m.worktreeUnlock
	if idx == 0 {
		m.closeWorktreeUnlock()
		return nil
	}
	if !st.stale && !st.second {
		st.second, st.selected = true, 0
		return nil
	}
	st.sent = true
	dial := m.verbDialer()
	params := map[string]any{"session": st.session, "force": !st.stale}
	return func() tea.Msg {
		var res struct {
			Path string `json:"path"`
		}
		err := callWorktreeVerb(dial, "unlock-worktree", "unlock the worktree", params, 60*time.Second, &res)
		return worktreeUnlockedMsg{Path: res.Path, Err: err}
	}
}

func (m *OS) handleWorktreeUnlocked(msg worktreeUnlockedMsg) {
	m.closeWorktreeUnlock()
	if msg.Err != nil {
		m.ShowNotification(msg.Err.Error(), "error", m.Settings.NotificationDuration*2)
		return
	}
	m.ShowNotification("Unlocked worktree "+shortenHome(msg.Path)+".", "info", m.Settings.NotificationDuration)
}

func (m *OS) renderWorktreeUnlock() (string, overlay.Geometry, []overlayRowHit) {
	st := &m.worktreeUnlock
	pal := m.overlayUI()
	bg := pal.Canvas
	width := overlay.DialogFitWidth(worktreeUnlockWidth, m.modalRoomWidth())
	inner := max(width-2, 1)

	var body []string
	text := func(s string, ink color.Color) {
		for _, l := range wrapPlain(s, inner) {
			body = append(body, dialogBodyLine(l, width, ink, bg))
		}
	}
	gap := func() { body = append(body, dialogBodyLine("", width, pal.FgDim, bg)) }
	branch := printableTitle(st.branch)
	title := "Unlock the worktree?"
	if st.second {
		title = "Unlock a live lock?"
	}
	body = append(body, dialogTitleLine(title, inner, width, pal.Fg, bg))
	gap()
	text("Git holds the worktree of "+branch+" locked:", pal.Fg)
	text("  "+shortenHome(st.path), pal.FgDim)
	if st.reason != "" {
		text("The lock says: "+printableTitle(st.reason), pal.FgDim)
	}
	gap()
	pid := worktree.LockPID(st.reason)
	switch {
	case st.stale && pid > 0:
		text("The process that locked it is gone. The lock is stale.", pal.Fg)
	case st.stale:
		text("No pane works in the worktree. The lock is stale.", pal.Fg)
	case st.second:
		text("The process still runs. After the unlock, git worktree prune can remove the worktree under it.", pal.Warn)
	case pid > 0:
		text("The process that locked it still runs. Unlock it only when you know it does not need the worktree.", pal.Warning)
	default:
		text("A pane of the session works in the worktree. Unlock it only when you know nothing needs the lock.", pal.Warning)
	}
	note := "Down moves to Yes, any other key back to No. Enter chooses."
	if st.sent {
		note = "Unlocking..."
	}
	body = append(body, dialogBodyLine(note, width, pal.FgMute, bg))
	body = append(body, chromekit.Fill(overlay.Style(bg).Render(" ")+overlay.DashRule(max(width-2, 0), bg, pal), width, bg))
	yes := "Yes, unlock"
	if !st.stale && !st.second {
		yes = "Yes"
	}
	for i, label := range []string{"No", yes} {
		body = append(body, dialogAnswerRow(label, st.selected == i, i == 1 && !st.stale, width, pal))
	}
	hints := []overlay.Hint{{Key: overlay.EnterKey(), Label: "choose"}, {Key: "esc", Label: "no"}}
	content, geo := overlay.Dialog{Title: "worktree lock", Width: width, Body: strings.Join(body, "\n"), Hints: hints}.Render(pal)
	return content, geo, nil
}
