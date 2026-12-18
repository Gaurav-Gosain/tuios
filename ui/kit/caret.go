package kit

import (
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/motion"
)

var slotInputLine = ui.DefineSlot("input.caret.line", ui.Spec{Fg: ui.Text, Bg: ui.Fill, Tone: ui.Accent, Line: cell.SingleUnderline})

const blinkHalf = 530 * time.Millisecond

type caret struct {
	terminal bool
	drawn    bool
	style    ui.CursorStyle
}

type blink struct {
	ver  uint64
	from time.Time
}

func caretFor(f *ui.Frame, focused bool, mode ui.CursorMode, s ui.CursorStyle, b *blink, ver uint64) caret {
	if !focused {
		b.from = time.Time{}
		return caret{}
	}
	if mode == ui.CursorTerminal || mode == ui.CursorAuto && f.HostCursor {
		return caret{terminal: true, style: s}
	}
	c := caret{drawn: true, style: s}
	if s.Blink != ui.BlinkOn || f.Motion != motion.Full {
		return c
	}
	if ver != b.ver || b.from.IsZero() || f.Now.Before(b.from) {
		b.ver, b.from = ver, f.Now
	}
	n := f.Now.Sub(b.from) / blinkHalf
	f.Wake(b.from.Add((n + 1) * blinkHalf))
	c.drawn = n%2 == 0
	return c
}

func (c caret) on(f *ui.Frame) uint16 {
	if c.style.Shape == ui.ShapeBar || c.style.Shape == ui.ShapeUnderline {
		return f.Style(slotInputLine, 0)
	}
	return f.Style(slotInputBlock, 0)
}

func (c caret) past(f *ui.Frame, x, y int) {
	switch c.style.Shape {
	case ui.ShapeBlock:
		f.Set(x, y, ' ', f.Style(slotInputBlock, 0))
	case ui.ShapeUnderline:
		f.Set(x, y, ' ', f.Style(slotInputLine, 0))
	default:
		f.Set(x, y, f.Glyph.Caret, f.Style(slotInputCaret, 0))
	}
}
