package phone

import (
	"slices"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
)

const (
	unsentWords = "Some of your typing possibly did not reach the pane."
	unsentWide  = 560
	unsentLeast = 225
)

type paneFind struct {
	open  *ui.Signal[bool]
	query *ui.Signal[string]
	found *ui.Signal[findCount]
	at    *termview.Match
	field *ui.TextInputElement
}

type findCount struct{ total, now int }

func newPaneFind() paneFind {
	return paneFind{open: ui.NewSignal(false), query: ui.NewSignal(""), found: ui.NewSignal(findCount{now: -1})}
}

func (n findCount) words(query string) string {
	switch {
	case query == "":
		return ""
	case n.total == 0:
		return "No match"
	case n.now >= 0:
		return itoa(n.now+1) + " of " + itoa(n.total)
	}
	if n.total == 1 {
		return "1 match"
	}
	return itoa(n.total) + " matches"
}

func (v *paneView) ground() s.Color { return tone.Pane }

func (v *paneView) bars() ui.Element {
	bars, scale := column(s.NoShrink(true), s.Background(v.ground)), textScale()
	size := bars.Size()
	ui.Watch(func() trayLift {
		if !v.chosen() {
			return trayLift{}
		}
		return trayLift{key: v.r.key(), h: size.Get().Height}
	}, func(now, _ trayLift) {
		if now.key != "" {
			v.a.term.strips.Set(now)
		}
	})
	bars.Children(func() {
		ui.Show(func() bool {
			err := v.p.state.Get().err
			return err != "" && (err != Offline || v.a.tightTyping())
		}, v.lostLine)
		ui.Show(func() bool {
			v.a.on()
			return v.a.viewOnly(v.r.Machine) || v.p.state.Get().refusal != ""
		}, func() {
			column(s.Padding(4, 12, 8, 12)).KeepFocus().Children(func() {
				v.a.typingRefused(v.r.Machine, func() error {
					v.p.state.Get()
					return v.p.Refusal()
				})
			})
		})
		ui.Show(func() bool { return v.p.state.Get().late > 0 }, func() {
			ui.DynamicOn(func() unsentForm {
				w, grown := size.Get().Width, max(1, scale())
				wide := w >= unsentWide*grown
				return unsentForm{v.a.tightTyping() && wide, wide, v.a.lay.Get().Short || v.a.halfFolded() || w < unsentLeast*grown}
			}, v.unsent)
		})
		ui.Show(v.find.open, v.findBar)
	})
	return bars
}

func (v *paneView) lostLine() {
	txt(func() string {
		h := v.p.state.Get()
		switch {
		case h.err != Offline:
			return h.err
		case h.waiting > 0:
			return Offline + " Keys wait."
		}
		return Offline + " Retrying."
	}, font.Small, tone.Need).Role(ui.RoleStatus).Style(s.Padding(6, 10))
}

type unsentForm struct{ tight, wide, low bool }

func (v *paneView) unsent(form unsentForm) {
	lost := func() bool { return v.p.state.Get().err != "" }
	drop := func() {
		v.p.DropUnsent()
		v.p.check()
	}
	send := func() {
		v.p.SendUnsent()
		v.p.check()
	}
	buttons := func() {
		button("Discard", lookQuiet, drop)
		button("Send now", lookPlain, send).Disabled(lost)
	}
	if form.tight {
		row(s.PaddingX(14), s.Gap(8)).KeepFocus().Children(func() {
			line(unsentWords, font.Small, tone.Need).Style(s.Grow(1), s.Basis(0))
			buttons()
		})
		return
	}
	words := func() {
		ui.Box().Style(s.Size(s.Px(8)), s.Radius(4), s.NoShrink(true), s.Background(tone.Need))
		txt(unsentWords, font.Small, tone.Text2).Style(s.Grow(1), s.Basis(0))
	}
	box := s.Of(s.Margin(4, 12, 8, 12), s.Radius(appui.PhoneSelRadius), s.Background(tone.Well))
	if form.wide {
		row(box, s.Padding(8, 8, 8, 16), s.Gap(10)).KeepFocus().Children(func() {
			words()
			buttons()
		})
		return
	}
	if form.low {
		pops(tap(unsentWords, nil).KeepFocus(), func(m *ui.Menu) {
			m.Item("Send now").Disabled(ui.Untrack(lost)).OnClick(send)
			m.Item("Discard").OnClick(drop)
		}).Style(box, s.Direction(s.Horizontal), s.Align(s.Center), s.MinHeight(touch), s.PaddingX(14), s.Gap(10)).Children(func() {
			ui.Box().Style(s.Size(s.Px(8)), s.Radius(4), s.NoShrink(true), s.Background(tone.Need))
			line("Unsent typing", font.Small, tone.Text2).Style(s.Grow(1), s.Basis(0))
			Icon("chevron-down", 14, tone.Text3)
		})
		return
	}
	column(box, s.Padding(12, 16), s.Gap(10)).KeepFocus().Children(func() {
		row(s.Gap(10)).Children(words)
		row(s.Gap(8), s.Wrap(true), s.Justify(s.End)).Children(buttons)
	})
}

func (a *App) openFind(r Route) {
	v := a.viewIn(r)
	if v == nil {
		return
	}
	if v.find.open.Peek() {
		v.find.field.Focus()
		return
	}
	v.find.at = nil
	v.find.query.Set("")
	v.find.found.Set(findCount{now: -1})
	v.find.open.Set(true)
}

func (v *paneView) closeFind() {
	v.find.open.Set(false)
	v.find.at = nil
	v.unselect()
	v.focus()
}

func (v *paneView) findStep(older bool) {
	f, t := &v.find, v.p.Term()
	ms := t.Find(f.query.Peek())
	if len(ms) == 0 {
		f.at = nil
		f.found.Set(findCount{now: -1})
		return
	}
	i := -1
	if f.at != nil {
		i = slices.IndexFunc(ms, func(m termview.Match) bool { return m.Row == f.at.Row && m.Col == f.at.Col })
	}
	switch {
	case i < 0 && older:
		i = len(ms) - 1
	case i < 0:
		i = 0
	case older:
		i = (i - 1 + len(ms)) % len(ms)
	default:
		i = (i + 1) % len(ms)
	}
	m := ms[i]
	f.at = &m
	f.found.Set(findCount{total: len(ms), now: i})
	t.Show(m)
	v.box.Repaint()
}

func (v *paneView) findBar() {
	f := &v.find
	ui.Shortcut(0, ui.KeyBack, v.closeFind)
	ui.Shortcut(0, ui.KeyEscape, v.closeFind)
	ui.Watch(f.query.Get, func(now, was string) {
		if now != was {
			if f.at != nil {
				v.unselect()
			}
			f.at = nil
			f.found.Set(findCount{total: len(v.p.Term().Find(now)), now: -1})
		}
	})
	words := func() string { return f.found.Get().words(f.query.Get()) }
	round := func(icon, label string, fn func()) {
		tap(label, fn).KeepFocus().Style(s.MinWidth(touch), s.MinHeight(48), s.Radius(22), s.Align(s.Center), s.Justify(s.Center)).Children(func() { Icon(icon, 20, tone.Text) })
	}
	row(s.Margin(4, 12, 8, 12), s.MinHeight(48), s.NoShrink(true), s.Radius(24), s.Background(tone.Well), s.Padding(0, 4, 0, 16), s.Gap(2)).Children(func() {
		Icon("search", 18, tone.Text3)
		f.field = pillText("Find in pane", "Find in pane", f.query).ReturnKey(ui.ReturnSearch).OnSubmit(func() { v.findStep(true) })
		f.field.AutoFocus()
		f.field.Style(s.Height(inputHeight(48)), s.Padding(10, 0, 10, 10))
		ui.Show(func() bool { return words() != "" }, func() {
			line(words, font.Small, tone.Text3).Role(ui.RoleStatus).Style(s.FontFeatures("cv11, ss01, tnum"), s.PaddingX(4), s.NoShrink(true))
		})
		round("chevron-up", "Previous match", func() { v.findStep(true) })
		round("chevron-down", "Next match", func() { v.findStep(false) })
		round("x", "Close the search", v.closeFind)
	})
}
