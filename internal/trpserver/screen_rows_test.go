package trpserver

import (
	"image/color"
	"math/rand"
	"reflect"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"tuios.dev/trp/msg"
	"tuios.dev/trp/state"
	"tuios.dev/vt"
)

func refScreenOf(t vt.Terminal) *state.Screen {
	w, h := t.Width(), t.Height()
	s := state.NewScreen(w, h)
	var text strings.Builder
	for y := range h {
		var line state.Line
		open, end := false, -1
		flush := func() {
			if open {
				line[len(line)-1].Text = text.String()
				text.Reset()
				open = false
			}
		}
		for x := range w {
			c := t.CellAt(x, y)
			if c == nil || c.Width == 0 {
				continue
			}
			st := refStyleOf(c)
			content := c.Content
			if content == "" {
				content = " "
			}
			if content == " " && st == (msg.Style{}) {
				flush()
				continue
			}
			if !open || line[len(line)-1].Style != st || end != x {
				flush()
				line = append(line, state.Run{Col: x, Style: st})
				open = true
			}
			text.WriteString(content)
			end = x + max(c.Width, 1)
		}
		flush()
		s.Lines[y] = line
	}
	pos := t.CursorPosition()
	s.Cursor = state.Cursor{X: min(max(pos.X, 0), w-1), Y: min(max(pos.Y, 0), h-1), Hidden: t.IsCursorHidden()}
	if t.CursorStyleSet() {
		shape, steady := t.CursorStyle()
		s.Cursor.Shape = int(shape) + 1
		s.Cursor.Blink = !steady
	}
	s.Title = t.Titles().Title
	return s
}

func refStyleOf(c *uv.Cell) msg.Style {
	st := msg.Style{Fg: refColourOf(c.Style.Fg), Bg: refColourOf(c.Style.Bg), UnderlineColor: refColourOf(c.Style.UnderlineColor), Link: c.Link.URL}
	a := c.Style.Attrs
	for _, m := range [...]struct {
		from uint8
		to   uint32
	}{
		{uv.AttrBold, state.Bold}, {uv.AttrFaint, state.Faint}, {uv.AttrItalic, state.Italic},
		{uv.AttrBlink, state.Blink}, {uv.AttrRapidBlink, state.Blink}, {uv.AttrReverse, state.Reverse},
		{uv.AttrConceal, state.Hidden}, {uv.AttrStrikethrough, state.Strike},
	} {
		if a&m.from != 0 {
			st.Attrs |= m.to
		}
	}
	if c.Style.Underline != ansi.UnderlineNone {
		st.Attrs |= state.Underline
	}
	return st
}

func refColourOf(c color.Color) uint32 {
	switch v := c.(type) {
	case nil:
		return 0
	case ansi.BasicColor:
		return state.Indexed | uint32(v)
	case ansi.IndexedColor:
		return state.Indexed | uint32(v)
	default:
		r, g, b, _ := c.RGBA()
		return state.RGB | (r>>8)<<16 | (g>>8)<<8 | b>>8
	}
}

var screenPieces = []string{
	"abc", "x y", "\xe4\xb8\x96", "e\xcc\x81", "\xf0\x9f\x91\x8d\xf0\x9f\x8f\xbd", "\r\n", "\x1b[31m", "\x1b[m",
	"\x1b[1;3;4m", "\x1b[2;5;6;7;8;9m", "\x1b[38;5;200m", "\x1b[48;2;10;20;30m", "\x1b[58;5;99m",
	"\x1b]8;id=k;https://example.com\x07", "\x1b]8;;\x07", "\x1b[2K", "\x1b[3@", "\x1b[2P", "\x1b[4X", "\t", "\x1b[2;3H",
	"   ", "\x1b[44m   \x1b[m",
}

// TestScreenOfMatchesCellAt checks that the screen read from cell rows is the
// one the cell by cell read gave, across colours, links, wide text and
// clusters.
func TestScreenOfMatchesCellAt(t *testing.T) {
	for seed := range int64(6) {
		rng := rand.New(rand.NewSource(seed))
		term := newViewTerm(13, 5)
		var r rowReader
		for step := range 200 {
			_, _ = term.Write([]byte(screenPieces[rng.Intn(len(screenPieces))]))
			got, want := screenOf(term, &r), refScreenOf(term)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("seed %d step %d:\n got %+v\nwant %+v", seed, step, got.Lines, want.Lines)
			}
		}
	}
}

// BenchmarkScreenOf reads a full screen of styled text, cell by cell and from
// cell rows.
func BenchmarkScreenOf(b *testing.B) {
	term := newViewTerm(200, 50)
	for i := range 50 {
		_, _ = term.Write([]byte("\x1b[3" + string(rune('1'+i%7)) + "m" + strings.Repeat("word ", 39) + "\x1b[m\r\n"))
	}
	b.Run("cellat", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			refScreenOf(term)
		}
	})
	b.Run("rows", func(b *testing.B) {
		var r rowReader
		b.ReportAllocs()
		for b.Loop() {
			screenOf(term, &r)
		}
	})
}

var _ = []any{color.RGBA{}, ansi.BasicColor(0), uv.Cell{}, msg.Style{}, state.Bold, vt.RowMap{}}
