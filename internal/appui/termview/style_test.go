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
