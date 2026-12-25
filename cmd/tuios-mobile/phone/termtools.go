package phone

import (
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
)

const (
	toolHeight = 48
	pasteWidth = 96
)

type selEnd struct {
	col, row int
	x, y     float32
}

type paneTools struct {
	w, h       float32
	selected   bool
	start, end selEnd
	paste      bool
	pasteAt    ui.Point
	latest     bool
	back       int
	look       bool
}

// toolsOf says which tools show over the pane. The number of lines back comes
// when the pane rests: one that changes in each frame of a scroll costs a new
// layout each time, and nobody can read it.
func (v *paneView) toolsOf(rect ui.Rect, f termview.Frame) paneTools {
	ps := &v.ps
	n := paneTools{w: rect.W, h: rect.H, look: ps.look}
	if ps.paste != nil && !ps.look {
		n.paste, n.pasteAt = true, *ps.paste
	}
	first, last := -1, -1
	for i, line := range f.Lines {
		if line.SelFrom < line.SelTo {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first >= 0 && ps.cellW > 0 && !ps.pressOnly && v.find.at == nil && rect.W >= touch && rect.H >= touch {
		left, right := f.Lines[first].SelFrom, f.Lines[last].SelTo
		n.selected = true
		n.start = selEnd{left, first, ps.offX + float32(left)*ps.cellW, ps.offY + float32(first)*ps.cellH}
		n.end = selEnd{right - 1, last, ps.offX + float32(right)*ps.cellW, ps.offY + float32(last+1)*ps.cellH}
	}
	back := v.p.Term().Offset()
	switch {
	case back > 0:
		back += int(ps.view.auto)
	case ps.view.held && ps.view.auto-ps.view.now() >= 2:
		back = int(ps.view.auto - ps.view.now() + 0.5)
	}
	if n.latest = back > 0 && first < 0 && rect.H >= 120; n.latest {
		if len(ps.hand.fingers) == 0 && ps.scroll.velocity == 0 {
			n.back = back
		}
	}
	return n
}

func (v *paneView) overlays() {
	is := func(fn func(paneTools) bool) func() bool { return func() bool { return fn(v.tools.Get()) } }
	ui.Show(is(func(n paneTools) bool { return n.selected }), func() {
		ui.Shortcut(0, ui.KeyBack, v.unselect)
		v.handle("Selection start", true)
		v.handle("Selection end", false)
		v.selectionBar()
	})
	ui.Show(is(func(n paneTools) bool { return n.paste }), v.pasteBubble)
	ui.Show(is(func(n paneTools) bool { return n.latest }), v.latest)
}

func (v *paneView) unselect() {
	v.p.Term().ClearSelection()
	v.box.Repaint()
}

func (v *paneView) at(fn func(n paneTools) (x, y float32)) s.Attr {
	return s.Of(s.Position(s.Absolute),
		s.Left(func() float32 { x, _ := fn(v.tools.Get()); return x }),
		s.Top(func() float32 { _, y := fn(v.tools.Get()); return y }))
}

func (v *paneView) handle(name string, start bool) {
	place := v.at(func(n paneTools) (float32, float32) {
		e, d := n.end, float32(10)
		if start {
			e, d = n.start, -10
		}
		return min(max(e.x+d, 10), n.w-10) - touch/2, min(max(e.y+d, 10), n.h-10) - touch/2
	})
	var (
		held   bool
		off    ui.Point
		anchor termview.Point
		el     ui.Element
	)
	drag := func(x, y float32, began, ended bool) {
		ps, t := &v.ps, v.p.Term()
		wx, wy := el.LocalToWindow(x, y)
		b := v.box.Bounds()
		x, y = wx-b.X, wy-b.Y
		switch {
		case began:
			n := v.tools.Peek()
			mine, other := n.end, n.start
			if start {
				mine, other = n.start, n.end
			}
			held = true
			off = ui.Point{X: ps.offX + (float32(mine.col)+0.5)*ps.cellW - x, Y: ps.offY + (float32(mine.row)+0.5)*ps.cellH - y}
			anchor = t.PointAt(other.col, other.row)
			return
		case !held:
			return
		}
		to := t.PointAt(ps.cellAt(x+off.X, y+off.Y))
		before := to.Row < anchor.Row || to.Row == anchor.Row && to.Col < anchor.Col
		t.Select(anchor)
		if start == before {
			t.Extend(to)
		}
		held = !ended
		v.box.Repaint()
	}
	el = ui.Box().Style(place, s.Size(s.Px(touch))).Label(name).KeepFocus().Children(func() {
		ui.Box().Style(s.Position(s.Absolute), s.Left(13), s.Top(13), s.Size(s.Px(18)), s.Radius(9), s.Background(tone.Accent), s.BorderWidth(2), s.BorderColor(tone.Pane))
	}).OnTouch(func(tc ui.Touch) {
		drag(tc.X, tc.Y, tc.Phase == ui.TouchBegan, tc.Phase == ui.TouchEnded || tc.Phase == ui.TouchCanceled)
	}).OnPointer(func(ev ui.PointerEvent) {
		if ev.Pointer != ui.PointerTouch {
			drag(ev.X, ev.Y, ev.Kind == ui.PointerPress, ev.Kind == ui.PointerRelease || ev.Kind == ui.PointerCancel)
		}
	})
}

type toolSizes struct{ scale, high func() float32 }

func toolSize() toolSizes {
	size := textSize(font.Button)
	return toolSizes{
		scale: func() float32 { return max(1, size()/font.Button.Size) },
		high:  func() float32 { return max(toolHeight, size()*font.Button.Line/font.Button.Size+22) },
	}
}

var bubbleStyle = s.Of(s.MinHeight(toolHeight), s.Radius(toolHeight/2), raisedStyle)

func (v *paneView) selectionBar() {
	size := toolSize()
	wide := func(n paneTools) float32 {
		w := 2 * 84 * size.scale()
		if n.look {
			w /= 2
		}
		return min(w, n.w-8)
	}
	place := v.at(func(n paneTools) (float32, float32) {
		w, high := wide(n), size.high()
		y := n.start.y - high - 36
		if y < 4 {
			if y = n.end.y + 36; y+high+4 > n.h {
				y = max(4, (n.h-high)/2)
			}
		}
		return min(max((n.start.x+n.end.x-w)/2, 4), n.w-w-4), y
	})
	part := func(label string, fn func()) {
		tap(label, fn).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Radius(toolHeight/2), s.Align(s.Center), s.Justify(s.Center)).KeepFocus().Children(func() {
			line(label, font.Button, tone.Text)
		})
	}
	row(place, bubbleStyle, s.Align(s.Stretch), s.Height(size.high), s.Overflow(s.Clip), s.Width(func() float32 { return wide(v.tools.Get()) })).Children(func() {
		part("Copy", v.copy)
		ui.Show(func() bool { return !v.tools.Get().look }, func() {
			ui.Box().Style(s.Width(1), s.MarginY(14), s.NoShrink(true), s.Background(tone.Line2))
			part("Paste", v.paste)
		})
	})
}

func (v *paneView) pasteBubble() {
	size := toolSize()
	place := v.at(func(n paneTools) (float32, float32) {
		at, w, high := n.pasteAt, pasteWidth*size.scale(), size.high()
		y := at.Y - high - 24
		if y < 4 {
			y = min(at.Y+24, n.h-high-4)
		}
		return min(max(at.X-w/2, 4), n.w-w-4), max(y, 4)
	})
	ui.Shortcut(0, ui.KeyBack, func() {
		v.ps.paste = nil
		v.box.Repaint()
	})
	tap("Paste", v.paste).Style(place, bubbleStyle, s.Width(func() float32 { return pasteWidth * size.scale() }), s.Align(s.Center), s.Justify(s.Center)).KeepFocus().Children(func() {
		line("Paste", font.Button, tone.Text)
	})
}

func (v *paneView) latest() {
	tap("Go to the end", func() {
		v.ps.follow(v.p.Term())
		v.box.Repaint()
	}).Style(s.Position(s.Absolute), s.Right(12), s.Bottom(12), bubbleStyle, s.Direction(s.Horizontal), s.Padding(0, 18, 0, 14), s.Gap(6), s.Align(s.Center)).KeepFocus().Children(func() {
		Icon("arrow-down", 16, tone.Text2)
		line("Latest", font.Header, tone.Text)
		line(func() string {
			if n := v.tools.Get().back; n > 1 {
				return itoa(n) + " lines"
			}
			return ""
		}, font.Small, tone.Text2)
	})
}

func (v *paneView) copy() { v.a.copySelection(v.p) }

func (v *paneView) paste() {
	v.ps.paste = nil
	v.box.Repaint()
	v.a.pasteInto(v.p)
}

func (a *App) copySelection(p *openPane) {
	t := p.Term()
	if !t.HasSelection() {
		a.say("Long press a word, then drag to choose text.", nil)
		return
	}
	if a.Hooks.Copy != nil {
		a.Hooks.Copy(t.SelectedText())
	} else {
		ui.Current().WriteClipboard(t.SelectedText())
	}
	t.ClearSelection()
	p.repaint()
	a.say("Copied.", nil)
}

func (a *App) pasteInto(p *openPane) {
	txt := ui.Current().Clipboard().Text()
	if txt == "" {
		a.say("The clipboard is empty.", nil)
		return
	}
	pasteText(p, txt)
	p.check()
	p.repaint()
}

func pasteText(p Pane, txt string) {
	t := p.Term()
	t.ClearSelection()
	t.ScrollToBottom()
	p.Send(t.Paste(txt))
}
