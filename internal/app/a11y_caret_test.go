package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	uv "github.com/charmbracelet/ultraviolet"
	"tuios.dev/vt"
)

func TestPaneCaretUsesCellBoundaries(t *testing.T) {
	for _, tc := range []struct {
		content             string
		width, column, want int
	}{
		{"a", 1, 1, 1},
		{"界", 2, 2, 1},
		{"界", 2, 1, 0},
		{"e\u0301", 1, 1, 2},
		{"a\u0323\u0301", 1, 1, 3},
		{"Ω", 2, 2, 1},
	} {
		if tc.content == "Ω" && vt.Backend == "ghostty" {
			continue
		}
		term := vt.NewWithScrollback(8, 1, 8)
		term.SetCell(0, 0, &uv.Cell{Content: tc.content, Width: tc.width})
		term.SetCell(tc.width, 0, &uv.Cell{Content: "Q", Width: 1})
		term.RestoreCursorPosition(tc.column, 0)
		text, caret, _ := a11yScreenText(&terminal.Window{Terminal: term})
		_ = term.Close()
		if text != tc.content+"Q" || caret != tc.want {
			t.Errorf("column %d in %+q got text %+q and offset %d, want %d", tc.column, tc.content+"Q", text, caret, tc.want)
		}
	}
}
