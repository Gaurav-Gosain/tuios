package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"tuios.dev/vt"
)

func TestPaneTextClipsHistoryToVisibleColumns(t *testing.T) {
	if vt.Backend == "ghostty" {
		t.Skip("Ghostty reflows history to the new width.")
	}
	for _, tc := range []struct{ full, visible string }{
		{"abcdMORE", "abcd"},
		{"abc界XYZ", "abc"},
		{"ab界MORE", "ab界"},
	} {
		term := vt.NewWithScrollback(14, 2, 40)
		_, _ = term.Write([]byte(tc.full + "\r\nQ!\r\n" + strings.Repeat("z\r\n", 9)))
		w := &terminal.Window{Terminal: term, CopyMode: &terminal.CopyMode{Active: true, CursorX: 1, CursorY: 1}}
		for _, width := range []int{4, 14} {
			term.Resize(width, 2)
			w.ScrollbackOffset = term.ScrollbackLen()
			text, caret, _ := a11yScreenText(w)
			first := tc.visible
			if width == 14 {
				first = tc.full
			}
			want := len([]rune(first)) + 2
			if text != first+"\nQ!" || caret != want {
				t.Errorf("at %d columns got %q and offset %d, want %q and %d", width, text, caret, first+"\nQ!", want)
			}
		}
		_ = term.Close()
	}
}
