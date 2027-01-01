package phone

import (
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
)

const (
	toolHeight = 48
	pasteWidth = 108
)

type selEnd struct {
	col, row int
	x, y     float32
}

type paneTools struct {
	w, h       float32
	textRight  float32
	selected   bool
	start, end selEnd
	paste      bool
	pasteAt    ui.Point
	latest     bool
	back       int
	look       bool
}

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
		n.textRight = ps.offX + float32(f.Cols)*ps.cellW
		n.start = selEnd{left, first, ps.offX + ps.edge(first, left, false)*ps.cellW, ps.offY + float32(first)*ps.cellH}
		n.end = selEnd{right - 1, last, ps.offX + ps.edge(last, right-1, true)*ps.cellW, ps.offY + float32(last+1)*ps.cellH}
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
	ui.Show(func() bool { return v.p.state.Get().opening }, func() {
		row(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(12), s.Right(12), s.Gap(8), s.Align(s.Center), s.Justify(s.Center)).IgnoreInput(true).Children(func() {
			breathes(7, tone.Accent)
			txt(func() string {
				if v.p.state.Get().waiting > 0 {
					return "Your typing waits for the connection."
				}
				return "Opening the pane"
			}, font.Small, tone.Text2).Role(ui.RoleStatus).Style(s.Shrink(1), s.MinWidth(0))
		})
	})
	is := func(fn func(paneTools) bool) func() bool { return func() bool { return fn(v.tools.Get()) } }
	ui.Show(is(func(n paneTools) bool { return n.selected }), func() {
		ui.Shortcut(0, ui.KeyBack, v.unselect)
		size := toolSize()
		layout := ui.NewMemo(func() selectionLayout {
			return v.tools.Get().selection(pasteWidth*size.scale(), size.high())
		})
		v.handle("Selection start", true, layout)
		v.handle("Selection end", false, layout)
		v.selectionBar(layout, size)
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

func (v *paneView) handle(name string, start bool, layout *ui.Memo[selectionLayout]) {
	origin := func(paneTools) (float32, float32) {
		at := layout.Get().end
		if start {
			at = layout.Get().start
		}
		return at.X, at.Y
	}
	dot := func(n paneTools) (float32, float32) {
		left, top := origin(n)
		x, y := n.end.x, n.end.y+8
		if start {
			x, y = n.start.x, n.start.y-8
		}
		return min(max(x-left, 8), touch-8), min(max(y-top, 8), touch-8)
	}
	place := v.at(origin)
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
		length := func(n paneTools) float32 {
			_, top := origin(n)
			_, y := dot(n)
			if start {
				return max(min(n.start.y, n.h)-top-y+4, 12)
			}
			return max(top+y-max(0, n.end.y)+4, 12)
		}
		stem := v.at(func(n paneTools) (float32, float32) {
			x, y := dot(n)
			if !start {
				y -= length(n)
			}
			return x - 1, y
		})
		spot := v.at(func(n paneTools) (float32, float32) {
			x, y := dot(n)
			return x - 8, y - 8
		})
		ui.Box().PassThrough(true).Style(stem, s.Width(2), s.Height(func() float32 { return length(v.tools.Get()) }), s.Background(tone.Accent))
		ui.Box().PassThrough(true).Style(spot, s.Size(s.Px(16)), s.Radius(8), s.Background(tone.Accent), s.BorderWidth(1), s.BorderColor(tone.Pane))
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

var bubbleStyle = s.Of(s.MinHeight(toolHeight), s.Radius(16), raisedStyle, grows())

type selectionLayout struct {
	bar        ui.Rect
	start, end ui.Point
}

func (n paneTools) selection(w, h float32) selectionLayout {
	if !n.look {
		w *= 2
	}
	w = min(w, n.w-8)
	x := func(col float32) float32 { return min(max(col-touch/2, 0), n.w-touch) }
	midX, midY := (n.start.x+n.end.x)/2, (n.start.y+n.end.y)/2
	bar := ui.Rect{X: min(max(midX-w/2, 4), n.w-w-4), W: w, H: h}
	a := ui.Point{X: x(n.start.x), Y: min(n.h-touch, max(0, n.start.y-8-touch/2))}
	b := ui.Point{X: x(n.end.x), Y: max(0, min(n.h-touch, n.end.y+8-touch/2))}
	split := min(max(midX, touch), n.w-touch)
	if n.start.x+8 <= split && n.end.x-8 >= split && n.w >= 2*touch {
		a.X = min(a.X, split-touch)
		b.X = max(b.X, split)
	} else {
		boundary := min(max(midY, touch), n.h-touch)
		a.Y = max(0, min(a.Y, boundary-touch))
		b.Y = min(n.h-touch, max(b.Y, boundary))
	}
	above, below := a.Y, n.h-b.Y-touch
	const inset = 4
	const slack = touch/2 - 8
	switch {
	case above >= h+2*inset:
		bar.Y = a.Y - h - inset
	case below >= h+2*inset:
		bar.Y = b.Y + touch + inset
	case n.textRight+32+w+inset <= n.w:
		bar.X = n.textRight + 32
		bar.Y = max(inset, min(midY-h/2, n.h-h-inset))
	case n.h >= h+2*touch+inset && (max(above, below)+slack >= h+inset || n.end.y-n.start.y < h):
		if above > below {
			bar.Y = inset
			a.Y = max(a.Y, h+inset)
			b.Y = max(b.Y, h+inset+touch)
		} else {
			bar.Y = n.h - h - inset
			b.Y = min(b.Y, bar.Y-touch)
			a.Y = min(a.Y, bar.Y-2*touch)
		}
	default:
		bar.Y = max(inset, min(max(midY-h/2, touch), n.h-h-touch))
		a.Y = max(0, min(a.Y, bar.Y-touch))
		b.Y = min(n.h-touch, max(b.Y, bar.Y+h))
	}
	return selectionLayout{bar: bar, start: a, end: b}
}

func (v *paneView) selectionBar(layout *ui.Memo[selectionLayout], size toolSizes) {
	place := v.at(func(paneTools) (float32, float32) {
		bar := layout.Get().bar
		return bar.X, bar.Y
	})
	part := func(label, icon string, ink s.Color, fn func()) {
		tap(label, fn).Style(s.Grow(1), s.Basis(0), s.MinWidth(touch), s.Direction(s.Horizontal), s.Gap(8), s.Radius(12), s.Align(s.Center), s.Justify(s.Center)).KeepFocus().Children(func() {
			ui.Show(func() bool { return size.scale() < largeText && v.tools.Get().w >= 2*pasteWidth+8 }, func() { Icon(icon, 20, ink) })
			line(label, font.Button, ink)
		})
	}
	row(place, bubbleStyle, s.Align(s.Stretch), s.Height(size.high), s.Overflow(s.Clip), s.Width(func() float32 { return layout.Get().bar.W })).Children(func() {
		part("Copy", "copy", tone.Accent, v.copy)
		ui.Show(func() bool { return !v.tools.Get().look }, func() {
			ui.Box().Style(s.Width(1), s.MarginY(14), s.NoShrink(true), s.Background(tone.Line2))
			part("Paste", "clipboard-paste", tone.Text, v.paste)
		})
	})
}

func (v *paneView) pasteBubble() {
	size := toolSize()
	width := func(n paneTools) float32 { return min(n.w-8, pasteWidth*size.scale()) }
	place := v.at(func(n paneTools) (float32, float32) {
		at, w, high := n.pasteAt, width(n), size.high()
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
	tap("Paste", v.paste).Style(place, bubbleStyle, s.Width(func() float32 { return width(v.tools.Get()) }), s.Direction(s.Horizontal), s.Gap(8), s.Height(size.high), s.Align(s.Center), s.Justify(s.Center)).KeepFocus().Children(func() {
		ui.Show(func() bool { return size.scale() < largeText && v.tools.Get().w >= pasteWidth+8 }, func() { Icon("clipboard-paste", 20, tone.Text2) })
		line("Paste", font.Button, tone.Text)
	})
}

func (v *paneView) latest() {
	tap("Go to the end", func() {
		v.ps.follow(v.p.Term())
		v.box.Repaint()
	}).Style(s.Position(s.Absolute), s.Right(12), s.Bottom(12), bubbleStyle, s.Direction(s.Horizontal), s.Padding(0, 10, 0, 14), s.Gap(8), s.Align(s.Center), s.MaxWidth(s.Percent(95))).KeepFocus().Children(func() {
		line(func() string {
			if n := v.tools.Get().back; n > 1 {
				return itoa(n) + " lines"
			}
			return ""
		}, font.Small, tone.Text2).Style(tabular, s.Shrink(1), s.MinWidth(0))
		line("Latest", font.Header, tone.Text)
		ui.Box().Style(s.Size(s.Px(28)), s.Radius(14), s.Align(s.Center), s.Justify(s.Center), s.Background(tone.Accent.Alpha(0.14))).Children(func() { Icon("arrow-down", 18, tone.Accent) })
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
	text := t.SelectedText()
	if text == "" {
		a.say("Long press a word, then drag to choose text.", nil)
		return
	}
	a.copyTerminalText(text)
	t.ClearSelection()
	p.repaint()
}

func (a *App) copyTerminalText(text string) {
	if a.Hooks.Copy != nil {
		a.Hooks.Copy(text)
	} else {
		ui.Current().WriteClipboard(text)
	}
	a.say("Copied.", nil)
}

func (a *App) pasteInto(p *openPane) {
	txt := ui.Current().Clipboard().Text()
	if txt == "" {
		a.say("The clipboard is empty.", nil)
		return
	}
	a.pasteTo(p, txt)
}

func (a *App) pasteTo(p *openPane, text string) {
	if !strings.ContainsAny(text, "\r\n") {
		pasteText(p, text)
		p.check()
		p.repaint()
		return
	}
	r := p.route
	v := a.viewIn(r)
	preview := strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	note := inWords(a.paneName(r), r.Session, r.Machine) + "\nThe terminal can run each line as a command."
	if strings.HasSuffix(preview, "\n") {
		note += " The text ends with a line break."
	}
	if len(preview) > 2048 {
		note += " You see only the first part. Paste sends all the text."
		preview = strings.ToValidUTF8(preview[:2048], "") + "…"
	}
	a.dialog.Set(&dialog{title: "Paste this text?", note: note, preview: preview, ok: "Paste", submit: func(string) {
		if !a.canSend(v) || !v.on || a.away.Peek() {
			a.say("Cannot paste. Check the pane and try again.", nil)
			return
		}
		p.Term().ClearSelection()
		v.send(p.Term().Paste(text))
	}})
}

func pasteText(p Pane, txt string) {
	t := p.Term()
	t.ClearSelection()
	t.ScrollToBottom()
	p.Send(t.Paste(txt))
}
