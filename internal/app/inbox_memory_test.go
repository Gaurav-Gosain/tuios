package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/charmbracelet/x/ansi"
)

func TestMemoryPressureNotice(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.Width, m.Height = 80, 24
	it := item("1", session.AttentionErrored, "", "", "Memory is low. Check these panes: review/docs (3 GiB).", 1)
	it.Name = "Low memory"
	m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{it}})
	m.OpenInbox("")
	frame, _, _, _ := m.renderCockpit()
	plain := ansi.Strip(frame)
	if strings.Contains(plain, "Low memod") || !strings.Contains(plain, "review/docs") || !strings.Contains(plain, "d dismiss") {
		t.Fatal(plain)
	}
}
