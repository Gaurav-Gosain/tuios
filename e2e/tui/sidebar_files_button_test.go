package tuie2e

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"

	"tuios.dev/shot"
)

func railFooterLine(s tuitest.Screen) (string, bool) {
	_, rows := s.Size()
	for y := rows - 1; y >= 0; y-- {
		if line := s.Line(y); strings.Contains(line, "«") {
			left, _, _ := strings.Cut(line, "«")
			return left, true
		}
	}
	return "", false
}

// TestSidebarFilesButtonHides holds appearance.sidebar.files_button
// (discussion #2829): off, the foot of the rail draws no files button. On,
// the default, it draws one.
//
// How this could pass wrongly: the off case could pass on a rail that never
// drew, or read the files section's header for the button. Both cases wait
// for the rail's header, then read only the footer row, the one with the
// collapse control, and the on case finds the button with the same reader.
func TestSidebarFilesButtonHides(t *testing.T) {
	for _, tc := range []struct {
		name   string
		config string
		shown  bool
	}{
		{"default", "", true},
		{"off", "[appearance.sidebar]\nfiles_button = false\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := t.TempDir()
			if tc.config != "" {
				writeConfig(t, base, tc.config)
			}
			term := startIn(t, base, startOpts{cols: 120, rows: 30})
			waitBoot(t, term)
			newWindow(t, term)
			toggleSidebarViaPalette(t, term)
			if err := term.WaitForText(sidebarHeader, uiTimeout); err != nil {
				t.Fatalf("the rail never came up: %v\n%s", err, term.Snapshot())
			}
			_ = term.WaitStable(uiTimeout)
			s := term.Screen()
			savePNG(t, s, shot.XTermPalette(), artifactDir(t), "rail-"+tc.name)
			footer, ok := railFooterLine(s)
			if !ok {
				t.Fatalf("the rail drew no footer with the collapse control\n%s", term.Snapshot())
			}
			if found := strings.Contains(footer, "files"); found != tc.shown {
				t.Fatalf("%s: files button shown = %v, want %v. Footer: %q\n%s", tc.name, found, tc.shown, footer, term.Snapshot())
			}
		})
	}
}
