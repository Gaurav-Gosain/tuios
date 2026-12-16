package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

func TestTMLChromeDropsEscapesInARenamedName(t *testing.T) {
	name := "from own\x1bP$qm\x1b\\er · ti\x1b_POC-MARK\x1b\\tle\x9d"
	win := &terminal.Window{ID: "tml-1", Kind: session.WindowKindTML, CustomName: name, Workspace: 1}
	m := newTestOS(win)

	owner, title, ok := tmlWindowParts(win)
	if !ok {
		t.Fatal("tmlWindowParts did not split the name")
	}
	tag, _ := m.tmlOwnerTag(win, &config.Settings{}, 80)
	label, _ := tmlRailLabel(win)
	for what, s := range map[string]string{"owner": owner, "title": title, "owner tag": tag, "rail label": label} {
		if strings.Contains(s, "\x1bP") || strings.Contains(s, "\x1b_") || strings.ContainsRune(s, 0x9d) {
			t.Fatalf("%s holds a raw escape string: %q", what, s)
		}
	}
	if owner != "ownP$qm\\er" || title != "ti_POC-MARK\\tle" {
		t.Fatalf("parts = %q, %q", owner, title)
	}
}
