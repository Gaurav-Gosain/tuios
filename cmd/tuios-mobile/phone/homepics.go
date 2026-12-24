package phone

import (
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

// The views of Home, as the setting home_view keeps them.
const (
	viewNeedsYou = "needs-you"
	viewAsk      = "ask"
	viewProjects = "projects"
)

// homeView is a view of Home as the person chooses it.
type homeView struct{ id, name, words string }

// homeViews are the views that a person can choose. A view goes in here when it
// is whole. A device that kept another one shows the first.
var homeViews = []homeView{
	{viewNeedsYou, "Needs you first", "Questions are at the top. Your agents are below."},
	{viewAsk, "Start something", "A text box is always ready for new work."},
	{viewProjects, "By project", "Each project shows its own agents."},
}

// homeViewChoice is the views side by side, each with a small picture of
// its layout. A touch chooses a view at once.
func homeViewChoice(now func() string, choose func(id string)) {
	scale := textScale()
	ui.Show(func() bool { return scale() >= hugeText }, func() { homeViewRows(now, choose) }, func() { homeViewColumns(now, choose) })
}

// homeViewRows is the choice for large text: each view on its own row, with its
// name and its words beside the picture.
func homeViewRows(now func() string, choose func(id string)) {
	column(s.Gap(12)).Children(func() {
		for _, v := range homeViews {
			on := func() bool { return now() == v.id }
			tap(v.name+", "+v.words, func() { choose(v.id) }).AccessSelected(on).
				Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Start), s.Gap(16), s.Radius(20), s.Pressed(s.Opacity(0.8), s.Background(s.Transparent))).Children(func() {
				column(s.Width(100), s.NoShrink(true)).Children(func() { homePicture(v.id, on) })
				column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
					txt(v.name, font.Name, tone.Text)
					txt(v.words, font.Small, tone.Text2)
				})
			})
		}
	})
}

func homeViewColumns(now func() string, choose func(id string)) {
	short := lowWindow()
	column(s.Gap(func() float32 {
		if short() {
			return 8
		}
		return 16
	})).Children(func() {
		row(s.Gap(12), s.Align(s.Start)).Children(func() {
			for _, v := range homeViews {
				on := func() bool { return now() == v.id }
				tap(v.name, func() { choose(v.id) }).AccessSelected(on).
					Style(columnStyle, s.Grow(1), s.Basis(0), s.MinWidth(0), s.NoShrink(false), s.Gap(10), s.Radius(20), s.Pressed(s.Opacity(0.8), s.Background(s.Transparent))).Children(func() {
					homePicture(v.id, on)
					txt(v.name, font.Line, tone.Text).Style(s.TextAlign(s.Center))
				})
			}
		})
		txt(func() string {
			for _, v := range homeViews {
				if v.id == now() {
					return v.words
				}
			}
			return ""
		}, font.Line, tone.Text2).Style(s.TextAlign(s.Center))
	})
}

// lowWindow tells whether the window is as low as a phone on its side.
func lowWindow() func() bool {
	size := ui.Current().Size()
	return func() bool {
		h := size.Get().Height
		return h > 0 && h < shortWindow
	}
}

// homePicture is a view of Home as simple shapes, in the colours of the app.
func homePicture(id string, on func() bool) {
	short := lowWindow()
	ring := func() s.Color {
		if on() {
			return tone.Text
		}
		return tone.Line2
	}
	ui.Box().Style(s.Padding(3), s.Radius(20), s.BorderWidth(2), s.BorderColor(ring), s.MarginBottom(4)).Children(func() {
		column(s.Radius(15), s.Overflow(s.Clip), s.Background(tone.Ground), s.Dynamic(func() s.Attr {
			if short() {
				return s.Of(s.Height(136), s.Padding(8, 9, 6, 9), s.Gap(5))
			}
			return s.Of(s.Height(152), s.Padding(12, 9, 8, 9), s.Gap(7))
		})).Children(func() {
			switch id {
			case viewNeedsYou:
				picBar(46, 6, tone.Text)
				picCard(func() {
					picAgent(tone.Need, 70)
					row(s.Gap(4)).Children(func() {
						picPill(tone.Fill2)
						picPill(tone.PrimBg)
					})
				})
				picAgent(tone.Work, 60)
				picAgent(tone.Ok, 74)
			case viewAsk:
				picBar(72, 6, tone.Text)
				ui.Box().Style(s.Height(1))
				picAgent(tone.Need, 66)
				picAgent(tone.Work, 52)
				ui.Box().Style(s.Grow(1))
				picCard(func() {
					picBar(58, 4, tone.Text3)
					row(s.PaddingTop(4)).Children(func() {
						ui.Box().Style(s.Size(s.Px(24), s.Px(10)), s.Radius(5), s.Background(tone.Fill2))
						ui.Box().Style(s.Grow(1))
						ui.Box().Style(s.Size(s.Px(12)), s.Radius(6), s.Background(tone.PrimBg))
					})
				})
			case viewProjects:
				row(s.Gap(5)).Children(func() {
					ui.Box().Style(s.Size(s.Px(30), s.Px(6)), s.Radius(3), s.Background(tone.Text))
					ui.Box().Style(s.Grow(1))
					ui.Box().Style(s.Size(s.Px(18), s.Px(9)), s.Radius(5), s.Background(tone.Need))
				})
				picCard(func() {
					picBar(38, 5, tone.Text)
					picAgent(tone.Need, 72)
					picAgent(tone.Ok, 54)
				})
				picCard(func() {
					picBar(50, 5, tone.Text)
					picAgent(tone.Work, 62)
				})
			}
			if id != viewAsk {
				ui.Box().Style(s.Grow(1))
			}
			row(s.Gap(5)).Children(func() {
				ui.Box().Style(s.Grow(1), s.Height(11), s.Radius(6), s.Background(tone.Fill2))
				ui.Box().Style(s.Size(s.Px(18), s.Px(11)), s.Radius(6), s.Background(tone.PrimBg))
			})
		})
		ui.Show(on, func() {
			row(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(-12), s.Justify(s.Center)).Children(func() {
				ui.Box().Style(s.Size(s.Px(22)), s.Radius(11), s.Background(tone.Text), s.BorderWidth(2), s.BorderColor(tone.Sheet), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					Icon("check", 13, tone.Sheet)
				})
			})
		})
	})
}

func picBar(percent, height float32, c s.Color) {
	ui.Box().Style(s.Width(s.Percent(percent)), s.Height(height), s.Radius(height/2), s.NoShrink(true), s.AlignSelf(s.Start), s.Background(c))
}

func picPill(c s.Color) {
	ui.Box().Style(s.Grow(1), s.Height(9), s.Radius(5), s.Background(c))
}

func picCard(content func()) {
	column(s.Gap(6), s.Padding(7), s.Radius(9), s.NoShrink(true), s.Background(tone.Raised), s.BorderWidth(1), s.BorderColor(tone.Line2)).Children(content)
}

// picAgent is an agent as a dot in the colour of its state and a line.
func picAgent(state s.Color, percent float32) {
	row(s.Gap(5), s.NoShrink(true)).Children(func() {
		ui.Box().Style(s.Size(s.Px(7)), s.Radius(4), s.NoShrink(true), s.Background(state))
		row(s.Grow(1), s.Basis(0)).Children(func() {
			ui.Box().Style(s.Width(s.Percent(percent)), s.Height(4), s.Radius(2), s.Background(tone.Text3))
		})
	})
}
