package phone

import (
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

const (
	viewNeedsYou = "needs-you"
	viewAsk      = "ask"
	viewProjects = "projects"
)

type homeView struct{ id, name, words string }

var homeViews = []homeView{
	{viewNeedsYou, "Needs you", "Questions are at the top. Your agents are below."},
	{viewAsk, "Start work", "A text box is always ready for new work."},
	{viewProjects, "By project", "Each project shows its own agents."},
}

func (a *App) homeViewChoice(pairing bool) {
	rows := func() bool {
		scale := a.scale()
		return scale >= hugeText && (!pairing || !a.wide() || scale > 1.8)
	}
	ui.Show(rows, func() { homeViewRows(a.homeNow, a.SetHome) }, func() { homeViewColumns(a.homeNow, a.SetHome) })
}

func homeViewRows(now func() string, choose func(id string)) {
	size, scale := ui.Current().Size(), textScale()
	narrow := func() bool { return size.Get().Width < 112+150*scale() }
	column(s.Gap(12)).Children(func() {
		for _, v := range homeViews {
			on := func() bool { return now() == v.id }
			tap(v.name+", "+v.words, func() { choose(v.id) }).AccessSelected(on).
				Style(s.Dynamic(func() s.Attr {
					if narrow() {
						return s.Of(s.Direction(s.Vertical), s.Align(s.Stretch))
					}
					return s.Of(s.Direction(s.Horizontal), s.Align(s.Center))
				}), s.Justify(s.Start), s.Gap(12), s.Radius(20), s.Background(s.Transparent)).Children(func() {
				column(s.Width(100), s.NoShrink(true), s.When(narrow, s.Order(1))).Children(func() { homePicture(v.id, on) })
				column(s.Dynamic(func() s.Attr {
					if narrow() {
						return s.Of(s.Basis(s.Auto))
					}
					return s.Of(s.Grow(1), s.Basis(0))
				}), s.MinWidth(0), s.Gap(4)).Children(func() {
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
					Style(columnStyle, s.Grow(1), s.Basis(0), s.MinWidth(0), s.NoShrink(false), s.Gap(8), s.Radius(20), s.Background(s.Transparent)).Children(func() {
					homePicture(v.id, on)
					txt(v.name, font.Line, tone.Text).Style(s.TextAlign(s.Center), s.FontWeight(500))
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

func lowWindow() func() bool {
	size := ui.Current().Size()
	return func() bool {
		h := size.Get().Height
		return h > 0 && h < shortWindow
	}
}

func homePicture(id string, on func() bool) {
	short := lowWindow()
	ring := func() s.Color {
		if on() {
			return tone.Accent
		}
		return tone.Line2
	}
	ui.Box().Style(s.Padding(3), s.Radius(20), s.BorderWidth(2), s.BorderColor(ring), s.MarginBottom(8)).Children(func() {
		column(s.Radius(15), s.Overflow(s.Clip), s.Background(tone.Ground), s.Dynamic(func() s.Attr {
			if short() {
				return s.Of(s.Height(120), s.Padding(8), s.Gap(4))
			}
			return s.Of(s.Height(136), s.Padding(8), s.Gap(6))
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
			row(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(-10), s.Justify(s.Center)).Children(func() {
				ui.Box().Style(s.Size(s.Px(22)), s.Radius(11), s.Background(tone.PrimBg), s.BorderWidth(2), s.BorderColor(tone.Sheet), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					Icon("check", 14, tone.PrimFg).Style(s.Size(s.Px(14)))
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
	column(s.Gap(6), s.Padding(7), s.Radius(9), s.NoShrink(true), raisedStyle).Children(content)
}

func picAgent(state s.Color, percent float32) {
	row(s.Gap(5), s.NoShrink(true)).Children(func() {
		ui.Box().Style(s.Size(s.Px(7)), s.Radius(4), s.NoShrink(true), s.Background(state))
		row(s.Grow(1), s.Basis(0)).Children(func() {
			ui.Box().Style(s.Width(s.Percent(percent)), s.Height(4), s.Radius(2), s.Background(tone.Text3))
		})
	})
}
