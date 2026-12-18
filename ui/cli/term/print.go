package term

import (
	"io"
	"os"
	"strings"

	xterm "golang.org/x/term"

	"tuios.dev/cell"
	"tuios.dev/ui"
)

// IsTerminal reports whether v, a reader or a writer, is a terminal.
func IsTerminal(v any) bool {
	f, ok := v.(*os.File)
	return ok && xterm.IsTerminal(int(f.Fd()))
}

// Width is the width of the terminal w writes to, or def when w is not a
// terminal.
func Width(w io.Writer, def int) int {
	if f, ok := w.(*os.File); ok {
		if cols, _, err := xterm.GetSize(int(f.Fd())); err == nil && cols > 0 {
			return cols
		}
	}
	return def
}

// Print writes a drawn frame to w and ends on the line after it. A terminal
// gets the colours. Anything else gets plain text with no trailing spaces.
func Print(w io.Writer, f *ui.Frame) error {
	b := f.Buf
	b.TouchAll()
	var g grounder
	g.apply(f)
	if !IsTerminal(w) {
		lines := strings.Split(b.String(), "\n")
		var out strings.Builder
		for _, l := range lines {
			out.WriteString(strings.TrimRight(l, " "))
			out.WriteByte('\n')
		}
		_, err := io.WriteString(w, out.String())
		return err
	}
	var out []byte
	for range b.H - 1 {
		out = append(out, '\n')
	}
	if b.H > 1 {
		out = append(out, "\x1b["...)
		out = appendInt(out, b.H-1)
		out = append(out, 'A')
	}
	out = append(out, '\r')
	enc := cell.NewEncoder(cell.DefaultCaps &^ (cell.CapScroll | cell.CapSync))
	enc.Inline, enc.CallerCursor = true, true
	b.TouchAll()
	out = enc.Encode(out, b, cell.Cursor{})
	_, y := enc.Pos()
	out = append(out, "\x1b[0m\r"...)
	for range b.H - y {
		out = append(out, '\n')
	}
	_, err := w.Write(out)
	return err
}
