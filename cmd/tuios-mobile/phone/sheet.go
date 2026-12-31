package phone

import (
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/mygo/v2/ui/mobile"
)

const (
	dialogInset = 24
	grabber     = 20
	sheetHead   = 72
	tightRoom   = 260
	pullAway    = 0.3
)

func (a *App) sheet(open *ui.Signal[bool], title string, tall float32, content func()) {
	a.sheetAs(open, title, fixed(title), tall, content)
}

func (a *App) sheetAs(open *ui.Signal[bool], label string, title func() string, tall float32, content func()) {
	a.sheetOver(open, label, title, tall, func() (func(), func()) { return nil, content })
}

func (a *App) sheetOver(open *ui.Signal[bool], label string, title func() string, tall float32, parts func() (stays, rest func())) {
	tight := tightOver()
	a.sheetFrame(open, label, tall, func() bool { return false }, func(grow s.Attr, height *ui.Signal[float32]) {
		stays, rest := parts()
		top := column(s.NoShrink(true), s.Padding(8, margin, 0, margin), s.Gap(16)).Children(func() {
			ui.Show(func() bool { return !tight() }, func() {
				row(s.Gap(12), s.MarginRight(-12)).Children(func() {
					txt(title, font.Sheet, tone.Text).Role(ui.RoleHeading).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MaxLines(3))
					iconButton("x", "Close", func() { open.Set(false) })
				})
			})
			if stays != nil {
				stays()
			}
		})
		var under ui.Element
		ui.ScrollView().Style(grow, s.MinHeight(0)).Children(func() {
			under = column(s.Padding(16, margin, 24, margin), s.Gap(16)).Children(rest)
		})
		ui.Watch(func() float32 { return top.Size().Get().Height + under.Size().Get().Height }, func(v, _ float32) { height.Set(v) })
	})
}

func (a *App) inMiddle() bool { return a.wide() || a.side.Get() }

func (a *App) sheetFrame(open *ui.Signal[bool], label string, tall float32, full func() bool, body func(grow s.Attr, height *ui.Signal[float32])) {
	c, inMiddle := ui.Current(), a.inMiddle
	shown := func(wide bool) *ui.Signal[bool] {
		on := ui.NewSignal(false)
		ui.Watch(func() bool { return open.Get() && inMiddle() == wide }, func(v, _ bool) { on.Set(v) })
		ui.Watch(on.Get, func(v, was bool) {
			if !wide && v != was && ui.Untrack(c.Preferences).ReduceMotion {
				c.DisableAnimations()
			}
			if was && !v && ui.Untrack(inMiddle) == wide {
				open.Set(false)
			}
		})
		return on
	}
	size, safe, tight := c.Size(), c.SafeArea(), tightOver()
	height := ui.NewSignal(float32(0))
	fits := func() []float32 {
		room, in, most := size.Get().Height, safe.Get(), tall
		if room <= 0 {
			return []float32{tall}
		}
		if in.Bottom >= keyboardRoom {
			most = max(tall, (room-in.Top-8)/room)
		}
		if full() || height.Get() == 0 {
			return []float32{most}
		}
		return []float32{min(most, (height.Get()+grabber+in.Bottom)/room)}
	}
	mobile.Sheet(shown(false), mobile.SheetOptions{DetentsFunc: fits, Background: tone.Sheet, Label: label, Animation: &sheetSpring}, func() { body(s.Of(s.Grow(1), s.Basis(0)), height) })
	a.centered(shown(true), func(panel ui.Element) {
		wide := func() float32 { return a.dialogWidth(full() && tight(), size.Get(), safe.Get()) }
		panel.Label(label).Style(columnStyle, s.MinWidth(280), s.Width(wide), s.MaxWidth(wide), s.PaddingX(4), s.PaddingTop(func() float32 {
			if tight() {
				return 0
			}
			return 12
		}), s.PaddingBottom(0), s.Gap(0), s.BorderWidth(0), s.Radius(24), s.Background(tone.Sheet), overKeyboard(0.86)).Children(func() { body(s.Shrink(1), height) })
		if open == a.menus.open || open == a.fs.open {
			at := a.touched.X
			panel.Style(s.Dynamic(func() s.Attr {
				l := a.lay.Get()
				if !l.First.Empty() && !l.Second.Empty() && l.Second.X > 0 {
					in, width := safe.Get(), size.Get().Width
					left, right := in.Left, width-l.First.W
					first, second := l.First.W-in.Left, l.Second.W-in.Right
					const minimum = 320
					if (at >= l.Second.X && second >= minimum) || (first < minimum && second > first) {
						left, right = l.Second.X, in.Right
					}
					w := s.Px(max(0, min(wide(), width-left-right-dialogInset)))
					return s.Of(s.Width(w), s.MaxWidth(w), s.MarginLeft(left), s.MarginRight(right))
				}
				if !a.halfFolded() {
					return s.Of()
				}
				fold := l.First.H
				top, bottom := safe.Get().Top, max(safe.Get().Bottom, size.Get().Height-fold)
				return s.Of(s.MaxHeight(s.Px(max(0, size.Get().Height-top-bottom-24))), s.MarginTop(top), s.MarginBottom(bottom))
			}))
		}
		pullsAway(panel, func() { open.Set(false) })
	})
}

func pullsAway(panel ui.Element, close func()) {
	size, tall, gone := ui.Current().Size(), panel.Size(), false
	panel.Draggable(nil, ui.DraggableOptions{
		Axis: s.Vertical, Bounds: &ui.Rect{H: 4000}, Animation: sheetSpring,
		Snap: func(p ui.Point) ui.Point {
			most := size.Peek().Height
			if gone = p.Y > min(most, tall.Peek().Height)*pullAway; gone {
				return ui.Point{Y: min(p.Y, most)}
			}
			return ui.Point{}
		},
		OnDragEnd: func(ui.Point) {
			if gone {
				close()
			}
		},
	})
}

func (a *App) dialogWidth(long bool, size ui.Size, in ui.Insets) float32 {
	if long {
		return min(size.Width-in.Left-in.Right-margin, 860)
	}
	return min(560, size.Width-margin)
}

func overKeyboard(tall float32) s.Attr {
	size, safe, tight := ui.Current().Size(), ui.Current().SafeArea(), tightOver()
	return s.Of(s.MaxHeight(func() s.Length {
		h, in, edge := size.Get().Height, safe.Get(), float32(margin)
		if tight() {
			edge = 8
		}
		return s.Px(min(h*tall, h-in.Top-in.Bottom-edge))
	}), s.MarginTop(func() float32 {
		if tight() {
			return safe.Get().Top - dialogInset
		}
		return 0
	}), s.MarginBottom(func() float32 {
		if tight() {
			return safe.Get().Bottom - dialogInset
		}
		if in := safe.Get().Bottom; in >= keyboardRoom {
			return in
		}
		return 0
	}))
}

func keyboardOver() func() bool {
	safe := ui.Current().SafeArea()
	return func() bool { return safe.Get().Bottom >= keyboardRoom }
}

func tightOver() func() bool {
	size, safe := ui.Current().Size(), ui.Current().SafeArea()
	return func() bool {
		in := safe.Get()
		return in.Bottom >= keyboardRoom && size.Get().Height-in.Top-in.Bottom < tightRoom
	}
}

func sheetRoom() func() float32 {
	size, safe, tight := ui.Current().Size(), ui.Current().SafeArea(), tightOver()
	return func() float32 {
		in, head := safe.Get(), float32(sheetHead)
		if tight() {
			head = 0
		}
		return size.Get().Height - in.Top - in.Bottom - head - grabber - margin - 8
	}
}
