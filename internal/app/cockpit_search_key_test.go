package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestAgentHeaderSearchKeys(t *testing.T) {
	for _, bound := range []bool{true, false} {
		m := inboxOS(t, zeroSettle())
		cfg := config.DefaultConfig()
		keys := cfg.Keybindings.Inbox
		keys[config.ActionInboxSelect], keys[config.ActionInboxEscape] = nil, nil
		if bound {
			keys[config.ActionInboxSelect] = []string{"f7"}
			keys[config.ActionInboxEscape] = []string{"f8"}
		}
		m.KeybindRegistry = config.NewKeybindRegistry(cfg)
		m.Width, m.Height = 104, 16
		m.OpenInbox("")
		if got := inboxText(m); !strings.Contains(got, "Search agents") || strings.Contains(got, "/ Search") || bound && !strings.Contains(got, "f7 Search") {
			t.Errorf("wrong search field: %s", got)
		}
		m.InboxStartSelect()
		m.InboxSelectType("missing")
		m.InboxSelectApply()
		for _, width := range []int{104, 48} {
			m.Width = width
			got := inboxText(m)
			if !strings.Contains(got, "No agent matches") || strings.Contains(got, "/") || strings.Contains(got, "esc shows all") {
				t.Errorf("wrong search shortcut at %d: %s", width, got)
			}
			if bound && (!strings.Contains(got, "Press f7") || !strings.Contains(got, "Press f8") || width == 104 && !strings.Contains(got, "f7 missing")) {
				t.Errorf("the search must offer f7 and f8 at %d: %s", width, got)
			}
			if !bound && !strings.Contains(got, "Click the search field") {
				t.Errorf("no way to change the search at %d: %s", width, got)
			}
		}
		if got := strings.Join(m.ckBoardEmptyLines(), " "); strings.Contains(got, "/ changes") || bound && !strings.Contains(got, "Press f7") {
			t.Errorf("wrong board shortcut: %s", got)
		}
		m.Width = 104
		m.InboxStartSelect()
		if got := inboxText(m); !strings.Contains(got, "Press Esc to cancel.") || strings.Contains(got, "shows all") || strings.Contains(got, "No agent matches") {
			t.Errorf("the editor still shows the last search result: %s", got)
		}
	}
}
