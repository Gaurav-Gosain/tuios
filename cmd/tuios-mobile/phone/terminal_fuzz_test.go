package phone

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
)

func FuzzTerminalView(f *testing.F) {
	for _, text := range []string{
		"one\r\ntwo\r\nthree\r\n", "👋🏾 日本語 e\u0301\t界", "\x1b[31mred\x1b[0m\r\nnext",
		"\x1b]8;;https://example.com\x1b\\link\x1b]8;;\x1b\\", "abc\rdef\b!",
	} {
		f.Add(text, uint8(12), uint8(3))
	}
	f.Fuzz(func(t *testing.T, text string, w, h uint8) {
		if len(text) > 8192 {
			t.Skip()
		}
		cols, rows := 1+int(w)%64, 1+int(h)%24
		term := termview.New(cols, rows, TermPalette(true), nil)
		split := len(text) / 2
		_, _ = term.Write([]byte(text[:split]))
		_ = term.Frame()
		_, _ = term.Write([]byte(text[split:]))
		term.ScrollBy(1)
		for range 2 {
			frame := term.Frame()
			if n := usedRows(frame); n < 0 || n > len(frame.Lines) {
				t.Fatalf("The view uses %d of %d rows.", n, len(frame.Lines))
			}
			_ = frameText(frame, 0, 0)
			for _, line := range frame.Lines {
				for i := range line.Runs {
					_ = roomFor(line, i, frame.Cols)
				}
			}
			p := term.PointAt(0, 0)
			term.SelectWord(p)
			_ = term.SelectedText()
			_ = term.LinkAt(p)
			term.ClearSelection()
			term.ScrollToBottom()
			term.Resize(1+cols/2, 1+rows/2)
		}
	})
}
