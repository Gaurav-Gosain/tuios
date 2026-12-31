package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

func TestQuickLookMarkdownKeepsSelectedLayoutUntilCopyEnds(t *testing.T) {
	m := &OS{Width: 120, Height: 40, Settings: config.Global, KeybindRegistry: config.NewKeybindRegistry(config.DefaultConfig())}
	target := quickLookTarget{path: "notes.md", name: "notes.md"}
	r := &quickLookResult{kind: "markdown", target: target, md: "![photo](pic.png)\n\nAfter"}
	m.quickLook = quickLookState{open: true, inside: true, target: target, res: r}
	draw := func() string {
		s, _, _ := m.renderQuickLook()
		return ansi.Strip(s)
	}
	if !strings.Contains(draw(), "Reading the image") || !m.QuickLookCopyStart() {
		t.Fatal("Cannot select the pending image.")
	}
	cm, _ := m.QuickLookCopy()
	cm.State = terminal.CopyModeVisualLine
	const note = "The image could not be read."
	m.applyQuickLookMDImage(quickLookMDImageMsg{res: r, key: "pic.png", note: note})
	screen := draw()
	selected, ok := m.QuickLookCopyText()
	if !ok || !strings.Contains(selected, "Reading the image") || !strings.Contains(screen, selected) {
		t.Fatalf("Screen and selection differ. Selection %q, screen %q", selected, screen)
	}
	m.QuickLookCopyEnd()
	if !strings.Contains(draw(), note) {
		t.Fatal("Quick Look still shows the pending image after copy mode ends.")
	}
}
