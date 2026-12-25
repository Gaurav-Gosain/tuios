package app

import (
	"fmt"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

func TestEveryDialogTakesItsKeysAndClicks(t *testing.T) {
	keys := map[string]tea.KeyPressMsg{
		overlay.EnterGlyph: {Code: tea.KeyEnter}, "enter": {Code: tea.KeyEnter},
		"esc": {Code: tea.KeyEscape}, "ctrl+u": {Code: 'u', Mod: tea.ModCtrl},
		"space": {Code: tea.KeySpace, Text: " "}, "tab": {Code: tea.KeyTab},
		"r": {Code: 'r', Text: "r"}, "q": {Code: 'q', Text: "q"},
		"pgdn": {Code: tea.KeyPgDown}, "pgup pgdn": {Code: tea.KeyPgDown},
		"↑↓": {Code: tea.KeyDown}, "up/down": {Code: tea.KeyDown},
	}
	for _, c := range ruleCases() {
		t.Run(c.name, func(t *testing.T) {
			open := func() *dialogKeysOS {
				d := openRule(t, c)
				d.wait(time.Second)
				if d.Renaming() {
					d.SetRenameText("notes")
				}
				d.screen()
				return d
			}
			state := func(d *dialogKeysOS) string {
				return fmt.Sprint(d.state(), d.worktreePrompt.Field, d.OverlayDrag.Active)
			}
			press := func(msg tea.KeyPressMsg) string {
				d := open()
				if _, cmd := fuzzInput(msg, d.OS); cmd != nil {
					d.cmds = append(d.cmds, cmd)
				}
				return state(d)
			}
			for _, code := range []rune{tea.KeyEnter, tea.KeyTab, tea.KeyBackspace, tea.KeyEscape} {
				msg := tea.KeyPressMsg{Code: code}
				want := press(msg)
				msg.Text = string(code)
				if got := press(msg); got != want {
					t.Errorf("associated text changed %q\n%s\n%s", code, want, got)
				}
			}
			h, ok := open().overlayHitByKind(c.hitKind())
			if !ok {
				t.Fatal("missing dialog")
			}
			if c.kind != overlayKindUpgradeOffer && len(h.Geo.Hints) == 0 {
				t.Fatal("no key hints")
			}
			for _, hint := range h.Geo.Hints {
				if hint.Empty() {
					continue
				}
				msg, known := keys[hint.Key]
				if !known {
					t.Fatalf("untested hint %q", hint.Key)
				}
				d := open()
				d.click(h.OriginX+hint.X1-1, h.OriginY+hint.Y0)
				if got, want := state(d), press(msg); got != want {
					t.Errorf("click on %q differs from key\n%s\n%s", hint.Key, want, got)
				}
			}
		})
	}
}
