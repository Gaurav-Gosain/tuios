package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestQuickLookSearchRepaintsCursor(t *testing.T) {
	m := &OS{Width: 120, Height: 40, Settings: config.Global, KeybindRegistry: config.NewKeybindRegistry(config.DefaultConfig())}
	target := quickLookTarget{path: "a.txt", name: "a.txt"}
	m.quickLook = quickLookState{open: true, inside: true, target: target, res: &quickLookResult{target: target, kind: "text", lines: []string{"abc"}}}
	m.QuickLookFind()
	m.QuickLookPromptKey("a", "a")
	m.QuickLookPromptKey("b", "b")
	before, _, _ := m.renderQuickLook()
	m.QuickLookPromptKey("left", "")
	after, _, _ := m.renderQuickLook()
	if m.quickLook.inputAt() != 1 || before == after {
		t.Fatal("Left did not move the visible cursor.")
	}
}
