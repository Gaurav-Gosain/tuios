package termview

import (
	"image/color"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"tuios.dev/vt"
)

// TestFrameCarriesTextStyles prints text in each style. The runs of the frame
// carry the line under the text with its color, and hidden text is blank.
func TestFrameCarriesTextStyles(t *testing.T) {
	term := New(80, 4, Palette{Fg: color.White, Bg: color.Black}, nil)
	_, _ = term.Write([]byte("\x1b[4mA\x1b[0m\x1b[4:3;58:2::255:80:80mB\x1b[0m\x1b[2;9mC\x1b[0m\x1b[4;8msecret\x1b[0mD\x1b[6 q"))
	f := term.Frame()
	runs := map[string]Run{}
	for _, r := range f.Lines[0].Runs {
		runs[r.Text] = r
	}
	if r := runs["A"]; r.Underline != uv.UnderlineSingle || r.UnderlineColor != r.Fg {
		t.Errorf("A: %+v, want one line in the color of the text", r)
	}
	red, _, _, _ := color.RGBA{R: 255}.RGBA()
	if r := runs["B"]; r.Underline != uv.UnderlineCurly || r.UnderlineColor == nil {
		t.Errorf("B: %+v, want a curly line with a color", r)
	} else if got, _, _, _ := r.UnderlineColor.RGBA(); got != red {
		t.Errorf("B: the line is %v, want red", r.UnderlineColor)
	}
	if r := runs["C"]; !r.Faint || !r.Strike {
		t.Errorf("C: %+v, want faint and strike", r)
	}
	if r := runs["      "]; r.Cells != 6 || r.Underline != uv.UnderlineNone {
		t.Errorf("hidden text shows: %+v", f.Lines[0].Runs)
	}
	if f.Cursor == nil || f.Cursor.Shape != vt.CursorBar || f.Cursor.Color != nil {
		t.Errorf("the cursor is %+v, want a bar without a color", f.Cursor)
	}
	_, _ = term.Write([]byte("\r\nsee \x1b]8;;https://example.com\x1b\\docs\x1b]8;;\x1b\\ now"))
	line := term.Frame().Lines[1].Runs
	if len(line) < 3 || line[0].Link || line[1].Text != "docs" || !line[1].Link || line[2].Link {
		t.Errorf("the link is not a run of its own: %+v", line)
	}
	_, _ = term.Write([]byte("\x1b]12;#ff8800\x1b\\"))
	if term.Frame().Cursor.Color == nil {
		t.Error("the cursor does not take the color of the program")
	}
}

// TestCaptureLines checks that a preview uses the terminal palette and never shows control sequences.
func TestCaptureLines(t *testing.T) {
	pal := Palette{Fg: color.White, Bg: color.Black}
	red := color.RGBA{R: 196, G: 61, B: 85, A: 255}
	pal.ANSI[1] = red
	lines := pal.CaptureLines("\x1b[1;31mFAIL\x1b[0m\r\n\x1b[38;2;3;4;5;48;5;1mA\x1b[7mB\x1b[0m\n\n\x1b]0;title\x07\x1b[2J$ \x1b[8mhide\x1b[0m界")
	if len(lines) != 4 || len(lines[0].Runs) != 1 || len(lines[1].Runs) != 2 || len(lines[2].Runs) != 0 || len(lines[3].Runs) != 3 {
		t.Fatalf("%+v", lines)
	}
	if r := lines[0].Runs[0]; r.Text != "FAIL" || !r.Bold || r.Fg != red {
		t.Error(r)
	}
	rgb := color.RGBA{3, 4, 5, 255}
	if a, b := lines[1].Runs[0], lines[1].Runs[1]; color.RGBAModel.Convert(a.Fg) != rgb || a.Bg != red || b.Fg != red || color.RGBAModel.Convert(b.Bg) != rgb {
		t.Error(a, b)
	}
	if r := lines[3].Runs; r[0].Text != "$ " || r[0].Fg != pal.Fg || r[1].Text != "    " || r[2].Text != "界" || r[2].Cells != 2 {
		t.Error(r)
	}
}
