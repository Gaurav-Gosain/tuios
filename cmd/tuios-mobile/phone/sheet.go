package phone

import (
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/mygo/v2/ui/mobile"
)

const (
	// dialogInset is the padding that ui.Dialog puts on each side of the panel.
	dialogInset = 24
	// grabber is the height of the grabber of a sheet.
	grabber = 20
	// sheetHead is the height of the title of a sheet.
	sheetHead = 72
	// tightRoom is the room over the keyboard under which a sheet or a dialog
	// leaves out what is not the text box and its button.
	tightRoom = 260
	// pullAway is the part of its height after which a dialog that is pulled
	// down goes.
	pullAway = 0.3
)

// sheet shows content over the screen while open is true: a panel from the
// bottom on a phone, a dialog on a tablet. Back, a touch outside and the button
// at its top right close it. A phone's sheet is as high as its content, and at
// most the part tall of the window. Then it scrolls. Over the keyboard it takes
// all the room that is left.
func (a *App) sheet(open *ui.Signal[bool], title string, tall float32, content func()) {
	a.sheetAs(open, title, fixed(title), tall, content)
}

// sheetAs is a sheet whose title follows signals. label is its name for screen
// readers.
func (a *App) sheetAs(open *ui.Signal[bool], label string, title func() string, tall float32, content func()) {
	a.sheetOver(open, label, title, tall, func() (func(), func()) { return nil, content })
}

// sheetOver is a sheet with a part that does not scroll, as a text box and its
// button, which must stay over the keyboard. parts makes both each time the
// sheet opens: the part that stays, and the rest, which scrolls below it.
func (a *App) sheetOver(open *ui.Signal[bool], label string, title func() string, tall float32, parts func() (stays, rest func())) {
	tight := tightOver()
	a.sheetFrame(open, label, tall, func() bool { return false }, func(grow s.Attr, height *ui.Signal[float32]) {
		stays, rest := parts()
		top := column(s.NoShrink(true), s.Padding(8, margin, 0, margin), s.Gap(16)).Children(func() {
			ui.Show(func() bool { return !tight() }, func() {
				row(s.Gap(12)).Children(func() {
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

// inMiddle reports whether sheets are dialogs in the middle of the window.
func (a *App) inMiddle() bool { return a.wide() || a.side.Get() }

// sheetFrame is the panel of a sheet or a dialog. body fills it, with grow on the
// part that takes the room, and says how high its content is. While full it
// takes all the room that it may have.
func (a *App) sheetFrame(open *ui.Signal[bool], label string, tall float32, full func() bool, body func(grow s.Attr, height *ui.Signal[float32])) {
	inMiddle := a.inMiddle
	shown := func(wide bool) *ui.Signal[bool] {
		on := ui.NewSignal(false)
		ui.Watch(func() bool { return open.Get() && inMiddle() == wide }, func(v, _ bool) { on.Set(v) })
		ui.Watch(on.Get, func(v, was bool) {
			if was && !v && ui.Untrack(inMiddle) == wide {
				open.Set(false)
			}
		})
		return on
	}
	size, safe, tight := ui.Current().Size(), ui.Current().SafeArea(), tightOver()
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
	ui.Dialog(shown(true), func(panel ui.Element) {
		wide := func() float32 { return a.dialogWidth(full() && tight(), size.Get(), safe.Get()) }
		panel.Label(label).Style(columnStyle, s.Width(wide), s.MaxWidth(wide), s.PaddingX(4), s.PaddingTop(func() float32 {
			if tight() {
				return 0
			}
			return 12
		}), s.PaddingBottom(0), s.Gap(0), s.BorderWidth(0), s.Radius(28), s.Background(tone.Sheet), overKeyboard(0.86), a.comesFrom(ui.Untrack(size.Get))).Children(func() { body(s.Shrink(1), height) })
		pullsAway(panel, func() { open.Set(false) })
	})
}

// pullsAway lets a finger pull a dialog down and throw it away, as a sheet of a
// phone. One that is let go near its place springs back.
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

// dialogWidth is the width of a dialog. A long one, for a window that the
// keyboard leaves low, has room for its buttons in one line.
func (a *App) dialogWidth(long bool, size ui.Size, in ui.Insets) float32 {
	if long {
		return min(size.Width-in.Left-in.Right-margin, 860)
	}
	return min(560, size.Width-margin)
}

// overKeyboard keeps a dialog in the room over the keyboard. tall is the part
// of the window that the dialog takes at most.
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

// keyboardOver reports whether the keyboard covers the bottom of the window.
func keyboardOver() func() bool {
	safe := ui.Current().SafeArea()
	return func() bool { return safe.Get().Bottom >= keyboardRoom }
}

// tightOver reports whether the keyboard leaves room for a text box and its
// button only, as on a phone on its side.
func tightOver() func() bool {
	size, safe := ui.Current().Size(), ui.Current().SafeArea()
	return func() bool {
		in := safe.Get()
		return in.Bottom >= keyboardRoom && size.Get().Height-in.Top-in.Bottom < tightRoom
	}
}

// sheetRoom is the height of what a sheet shows below its title.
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
