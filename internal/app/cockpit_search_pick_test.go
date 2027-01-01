package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/charmbracelet/x/ansi"
)

// TestSearchKeepsARowSelected puts the cursor on a finished agent and then
// narrows the list so that the agent is hidden. A snapshot of the daemon that
// comes after the view opens moves the cursor from the agent to its item,
// and a second snapshot can take the item away before the search. The list
// must have a selected row after the person narrows it, and esc must offer to
// show the rest. An item that the daemon takes away later still leaves the
// choice to the person.
func TestSearchKeepsARowSelected(t *testing.T) {
	finished := item("fin", session.AttentionFinished, "work", "w-docs", "", 10)
	finished.Host, finished.Name = "build", "docs-cli"
	notice := item("note", session.AttentionNotice, "work", "w-scratch", "Ready", 20)
	notice.Host, notice.Name = "build", "scratch"
	open := func(t *testing.T) *OS {
		t.Helper()
		m := inboxOS(t, zeroSettle())
		m.Width, m.Height = 200, 55
		m.KeybindRegistry = config.NewKeybindRegistry(config.DefaultConfig())
		m.FederationHosts = []FederationHost{{Name: "build", Status: "up", Sessions: []FederationSession{{
			Name: "work", WindowCount: 2, Agents: []FederationAgent{
				{ID: "w-docs", Title: "docs-cli", State: "done", Harness: "codex", StateAt: 1},
				{ID: "w-scratch", Title: "scratch", State: "idle", Harness: "claude-code", StateAt: 1},
			},
		}}}}
		m.OpenInbox("")
		if e, ok := m.cockpitAgent(); !ok || e.Title != "docs-cli" {
			t.Fatalf("the view opened on %q, want docs-cli", e.Title)
		}
		m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{finished}})
		m.renderInbox()
		if m.Inbox.ck.key != "i:fin" {
			t.Fatalf("the snapshot left the cursor on %q, want the item of docs-cli", m.Inbox.ck.key)
		}
		return m
	}
	search := func(m *OS, text string) {
		m.InboxStartSelect()
		m.InboxSelectType(text)
		m.InboxSelectApply()
	}
	check := func(t *testing.T, m *OS, title, hint string) {
		t.Helper()
		out, _, _ := m.renderInbox()
		frame := ansi.Strip(out)
		e, ok := m.cockpitAgent()
		if !ok || e.Title != title {
			t.Errorf("the selected agent is %q, want %q", e.Title, title)
		}
		if strings.Contains(frame, "Choose a row") || !strings.Contains(frame, hint) {
			t.Errorf("the key bar does not say %q:\n%s", hint, frame)
		}
	}
	t.Run("selector", func(t *testing.T) {
		m := open(t)
		search(m, "name:scratch")
		check(t, m, "scratch", "esc clear search")
		m.CockpitEscape()
		check(t, m, "scratch", "esc close")
	})
	t.Run("item gone before the search", func(t *testing.T) {
		m := open(t)
		work := &m.FederationHosts[0].Sessions[0]
		work.Agents = work.Agents[1:]
		m.applyInboxSnapshot(InboxSnapshotMsg{})
		if m.renderInbox(); !m.cockpitNeedsChoice() {
			t.Fatalf("the cursor is on %q, want no row before the search", m.Inbox.ck.key)
		}
		search(m, "name:scratch")
		check(t, m, "scratch", "esc clear search")
	})
	t.Run("chip", func(t *testing.T) {
		m := open(t)
		m.cockpitChip(ckIdle)
		check(t, m, "scratch", "esc clear filter")
	})
	t.Run("item taken away after the search", func(t *testing.T) {
		m := open(t)
		other := notice
		other.ID, other.Window, other.Name = "note2", "w-other", "scratch"
		m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{notice, other}})
		search(m, "name:scratch")
		m.cockpitSelectKey("i:note2")
		m.renderInbox()
		m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{notice}})
		out, _, _ := m.renderInbox()
		if !strings.Contains(ansi.Strip(out), "Choose a row") {
			t.Errorf("the cursor moved to another row by itself, to %q", m.Inbox.ck.key)
		}
	})
}
