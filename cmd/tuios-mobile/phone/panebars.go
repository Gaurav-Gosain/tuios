package phone

import (
	"cmp"
	"errors"
	"slices"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
)

// ErrInputFull says that the phone refused the entire new input.
var ErrInputFull = errors.New("The phone could not keep new input. Try a smaller paste.")

const (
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
	bars := column(s.NoShrink(true), s.Background(v.ground))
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
		ui.Show(func() bool { return v.p.state.Get().opening }, func() {
			txt("Opening the pane", font.Small, tone.Text3).Role(ui.RoleStatus).Style(s.Padding(6, 12))
		})
		ui.Show(func() bool {
			err := v.p.state.Get().err
			return err != "" && (err != Offline || v.a.tightTyping())
		}, v.lostLine)
		ui.Show(func() bool {
			v.a.on()
			refused := v.p.state.Get().refusal != "" && !v.inputFull()
			return refused || v.a.viewOnly(v.r.Machine) && v.chosen()
		}, func() {
			column(s.Padding(4, 12, 8, 12)).KeepFocus().Children(func() {
				v.a.typingRefused(v.r.Machine, func() error {
					v.p.state.Get()
					return v.p.Refusal()
				})
			})
		})
		ui.Show(v.inputFull, func() {
			row(s.PaddingX(12), s.Gap(8)).KeepFocus().Children(func() {
				txt(ErrInputFull.Error(), font.Small, tone.Need).Role(ui.RoleStatus).Style(s.Grow(1), s.Basis(0))
				ui.Show(func() bool { return v.p.state.Get().late == 0 }, func() {
					column().Children(func() {
						ui.Show(func() bool { return v.p.state.Get().saved }, func() {
							button("Discard copy", lookQuiet, func() { v.dismissInputLimit(true) })
						})
						button("OK", lookPlain, func() { v.dismissInputLimit(false) })
					})
				})
			})
		})
		v.inputNotices(true)
		ui.Show(v.find.open, v.findBar)
	})
	return bars
}

func (v *paneView) inputNotices(above bool) ui.Element {
	bars := column(s.NoShrink(true), s.Background(v.ground))
	size, scale := bars.Size(), textScale()
	bars.Children(func() {
		ui.Show(func() bool {
			h := v.p.state.Get()
			if h.waiting == 0 && h.late == 0 {
				return false
			}
			v.a.on()
			needsRoom := v.a.shortInput() || v.a.agentsOn(v.r.Machine) && asksAt(v.a.machineOf(v.r.Machine), v.r)
			return needsRoom == above
		}, func() {
			ui.Show(func() bool { return v.p.state.Get().waiting > 0 }, func() {
				txt("Your typing waits for the connection.", font.Small, tone.Need).Role(ui.RoleStatus).Style(s.Padding(4, 12))
			})
			ui.Show(func() bool {
				return v.p.state.Get().late > 0 && v.a.shortInput() && !(singleLineInput() && v.a.barFor(v.r))
			}, func() {
				v.pendingButton(false).Style(s.MarginX(8))
			})
			ui.Show(func() bool { return v.p.state.Get().late > 0 && !v.a.shortInput() }, func() {
				ui.DynamicOn(func() unsentForm {
					w, grown := size.Get().Width, max(1, scale())
					wide := w >= unsentWide*grown
					low := v.a.lay.Get().Short || v.a.halfFolded() || v.win.Get().Height-v.room.Get().Bottom < 400*grown
					return unsentForm{v.a.tightTyping() && wide, wide, low || w < unsentLeast*grown}
				}, v.unsent)
			})
		})
	})
	return bars
}

func keyboardLeaves(height float32) bool {
	c := ui.Current()
	in := c.SafeArea().Get()
	return in.Bottom >= keyboardRoom && c.Size().Get().Height-in.Top-in.Bottom < height
}

func (a *App) shortInput() bool {
	return singleLineInput() || !a.lay.Get().Short && keyboardLeaves(310)
}
func singleLineInput() bool { return keyboardLeaves(150) }

func (v *paneView) pendingButton(beside bool) ui.Element {
	state := v.p.state
	count := func() string {
		n := state.Get().late
		if n >= 4096 {
			return itoa((n+1023)/1024) + " KB"
		}
		return itoa(n) + " B"
	}
	notice := func() string { return cmp.Or(state.Get().notice, "Text waits") + " (" + count() + ")" }
	warning := func() string {
		h := state.Get()
		label := cmp.Or(h.notice, "Your typing waits for you")
		if h.late >= 4096 {
			label += " (" + count() + ")"
		}
		return label + ". Check the pane before you send."
	}
	open := ui.NewSignal(false)
	ui.DialogBase(open, func(back, panel ui.Element) {
		back.Style(s.Justify(s.End), s.Padding(func() s.Edges {
			in := v.room.Get()
			return s.Edges{Top: in.Top + 2, Bottom: in.Bottom + 2, Left: in.Left + 6, Right: in.Right + 6}
		}))
		close := func() { open.Set(false) }
		blocked := func() bool {
			h := state.Get()
			return h.err != "" || h.noRetry || h.closed || h.late == 0 || !v.chosen()
		}
		panel.Label(warning).Style(columnStyle, s.Width(s.Fill), s.MaxWidth(680), s.Justify(s.SpaceBetween), s.Dynamic(func() s.Attr {
			if beside {
				return s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Background(tone.Sheet), s.Radius(18))
			}
			return s.Height(s.Fill)
		})).Children(func() {
			fontSize := textSize(font.Small)
			actionSize := textSize(font.Button)
			txt(notice, font.Small, tone.Need).Role(ui.RoleStatus).Style(s.MinWidth(0), s.Shrink(1), s.Padding(2, 10), s.Background(tone.Sheet), s.Radius(16), s.FontSize(func() float32 {
				if beside {
					return min(19, fontSize())
				}
				return fontSize()
			}))
			width := func() s.Length {
				if beside {
					return s.Px(320)
				}
				return s.Fill
			}
			row(s.Width(width), s.Align(s.Stretch), s.Gap(4), s.NoShrink(true), s.Padding(2, 4), s.Background(tone.Sheet), s.Radius(18)).Children(func() {
				action := func(label string, look look, run func()) ui.Element {
					bg, fg := look.colors()
					return tap(label, run).Style(s.Grow(1), s.Basis(0), s.Padding(3, 6), s.MinHeight(48), s.Align(s.Center), s.Justify(s.Center), s.Background(bg), s.Radius(controlRadius)).Children(func() {
						txt(label, font.Button, fg).Style(s.TextAlign(s.Center), s.FontSize(func() float32 { return min(20, actionSize()) }))
					})
				}
				action("Keep text", lookQuiet, close).Description("Close this message. Keep the text for later.")
				action("Discard text", lookDanger, func() { close(); v.discardInput() }).Description("Remove the text from this device.")
				action("Send text", lookPlain, func() {
					v.p.check()
					if !ui.Untrack(blocked) {
						close()
						v.p.SendUnsent()
						v.p.check()
					}
				}).Disabled(blocked).Description("Send the text to this terminal now.")
			})
		})
	})
	return tap(warning, func() { open.Set(true) }).KeepFocus().Style(s.MinHeight(touch), s.Radius(controlRadius), s.Background(tone.Well), s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Gap(6)).Children(func() {
		Icon("circle-alert", 18, tone.Need)
		if beside {
			size := textSize(font.Small)
			txt(count, font.Small, tone.Need).Style(s.FontSize(func() float32 { return min(19, size()) }))
			return
		}
		txt(notice, font.Small, tone.Need).Style(s.Shrink(1))
		Icon("chevron-right", 16, tone.Text2)
	})
}

func (v *paneView) lostLine() {
	txt(func() string {
		h := v.p.state.Get()
		switch {
		case h.err != Offline:
			return h.err
		case h.waiting > 0:
			return Offline
		}
		return Offline + " Retrying."
	}, font.Small, tone.Need).Role(ui.RoleStatus).Style(s.Padding(6, 10))
}

func (v *paneView) inputFull() bool {
	return v.p.state.Get().refusal != "" && errors.Is(v.p.Refusal(), ErrInputFull)
}

func (v *paneView) dismissInputLimit(discardCopy bool) {
	if owner, ok := v.p.Pane.(inputOwner); ok {
		owner.DismissInputLimit(discardCopy)
	} else {
		v.p.DropUnsent()
	}
	v.p.check()
}

func (v *paneView) discardInput() {
	v.p.DropUnsent()
	v.p.check()
}

type unsentForm struct{ tight, wide, low bool }

func (v *paneView) unsent(form unsentForm) {
	lost := func() bool {
		h := v.p.state.Get()
		return h.err != "" || h.noRetry
	}
	size := func(before, after string) string {
		n := v.p.state.Get().late
		if n < 4096 {
			return ""
		}
		return before + itoa((n+1023)/1024) + " KB" + after
	}
	warning := func() string {
		return cmp.Or(v.p.state.Get().notice, "Your typing waits for you") + size(" (", ")") + ". Check the pane before you send."
	}
	send := func() {
		v.p.SendUnsent()
		v.p.check()
	}
	buttons := func() {
		button("Discard", lookQuiet, v.discardInput)
		button("Send now", lookPlain, send).Disabled(lost)
	}
	if form.tight {
		row(s.Padding(4, 14), s.Gap(8)).KeepFocus().Children(func() {
			txt(warning, font.Small, tone.Need).Role(ui.RoleStatus).Style(s.Grow(1), s.Basis(0))
			buttons()
		})
		return
	}
	words := func() {
		ui.Box().Style(s.Size(s.Px(8)), s.Radius(4), s.NoShrink(true), s.Background(tone.Need))
		txt(warning, font.Small, tone.Text2).Role(ui.RoleStatus).Style(s.Grow(1), s.Basis(0))
	}
	box := s.Of(s.Margin(4, 12, 8, 12), s.Radius(appui.PhoneSelRadius), s.Background(tone.Well))
	if form.wide {
		row(box, s.Padding(8, 16), s.Gap(10)).KeepFocus().Children(func() {
			words()
			buttons()
		})
		return
	}
	if form.low {
		pops(tap(warning, nil).KeepFocus(), func(m *ui.Menu) {
			m.Item("Send now").Disabled(ui.Untrack(lost)).OnClick(send)
			m.Item("Discard").OnClick(v.discardInput)
		}).Style(box, s.Direction(s.Horizontal), s.Align(s.Center), s.MinHeight(touch), s.PaddingX(8), s.Gap(6)).Children(func() {
			ui.Box().Style(s.Size(s.Px(8)), s.Radius(4), s.NoShrink(true), s.Background(tone.Need))
			txt(func() string {
				if notice := v.p.state.Get().notice; notice != "" {
					return notice + size(" (", ")")
				}
				return "Text waits" + size(", ", "")
			}, font.Small, tone.Text2).Style(s.Grow(1), s.Basis(0))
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
	v.ps.following = false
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
	ps := &v.ps
	ps.scroll = paneScroll{}
	ps.view.held, ps.view.part = false, 0
	t.Show(m)
	if fit := ps.shownTo - ps.shownFrom; fit > 0 && t.Offset() > 0 {
		if y := int(m.Row - t.PointAt(0, 0).Row); y >= fit {
			t.ScrollBy(fit/2 - y)
		}
	}
	left := float32(m.Col) * ps.cellW
	right := (float32(m.End) - ps.visibleCols) * ps.cellW
	ps.panX = min(left, max(ps.panX, right))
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
				v.ps.following = false
			}
			f.at = nil
			f.found.Set(findCount{total: len(v.p.Term().Find(now)), now: -1})
		}
	})
	words := func() string { return f.found.Get().words(f.query.Get()) }
	round := func(icon, label string, fn func()) {
		tap(label, fn).KeepFocus().Style(s.MinWidth(touch), s.MinHeight(48), s.Radius(12), s.Align(s.Center), s.Justify(s.Center)).Children(func() { Icon(icon, 20, tone.Text) })
	}
	scale := textScale()
	bar := row(s.Margin(4, 12, 8, 12), s.MinHeight(48), s.NoShrink(true), s.Radius(12), s.Background(tone.Well), s.PaddingX(4))
	size := bar.Size()
	stacked := func() bool { return fewLetters(size.Get().Width, scale()) }
	bar.Style(s.Dynamic(func() s.Attr {
		if stacked() {
			return s.Of(s.Direction(s.Vertical), s.Align(s.Stretch), s.PaddingBottom(10))
		}
		return s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.PaddingY(4))
	})).Children(func() {
		row(s.PaddingLeft(8), s.MinWidth(0), s.Dynamic(func() s.Attr {
			if stacked() {
				return s.Width(s.Fill)
			}
			return s.Of(s.Grow(1), s.Basis(0))
		})).Children(func() {
			Icon("search", 18, tone.Text3)
			f.field = pillText("Find in pane", "Find in pane", f.query).ReturnKey(ui.ReturnSearch).OnSubmit(func() { v.findStep(true) })
			f.field.AutoFocus()
			f.field.Style(s.Height(inputHeight(48)), s.Padding(8, 0, 8, 8))
		})
		row(s.Justify(s.End), s.MinWidth(0), s.Gap(8)).Children(func() {
			ui.Show(func() bool { return words() != "" }, func() {
				line(words, font.Small, tone.Text2).Role(ui.RoleStatus).Style(tabular, s.Padding(4, 8), s.Radius(8), s.Background(tone.Fill), s.MinWidth(0), s.Shrink(1))
			})
			ui.Show(func() bool { return f.found.Get().now >= 0 }, func() {
				round("copy", "Copy match", func() {
					match := v.p.Term().SelectedText()
					if f.at == nil || match == "" || !strings.EqualFold(match, f.query.Peek()) {
						v.a.say("The match changed. Find it again.", nil)
						return
					}
					v.a.copyTerminalText(match)
				})
			})
			round("chevron-up", "Previous match", func() { v.findStep(true) })
			round("chevron-down", "Next match", func() { v.findStep(false) })
			round("x", "Close the search", v.closeFind)
		})
	})
}
