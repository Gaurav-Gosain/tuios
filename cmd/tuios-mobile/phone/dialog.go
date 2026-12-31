package phone

import (
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

type dialog struct {
	title, note, ok, value string
	preview                string
	input, risky           bool
	run, submit            func(string)
	why                    *whyNot
}

func (a *App) askName(title, ok, value string, run func(string)) {
	a.dialog.Set(&dialog{title: title, ok: ok, value: value, input: true, run: run})
}

func (a *App) askSure(title, note, ok string, run func()) {
	a.dialog.Set(&dialog{title: title, note: note, ok: ok, risky: true, run: func(string) { run() }})
}

func titleSize() func() float32 {
	size, small := textSize(font.Sheet), textSize(font.Header)
	scale, window := textScale(), ui.Current().Size()
	return func() float32 {
		if scale() >= hugeText && window.Get().Width < oneColumn {
			return small()
		}
		return size()
	}
}

func (a *App) centered(open *ui.Signal[bool], body func(ui.Element)) {
	size := ui.Current().Size()
	ui.DialogBase(open, func(back, panel ui.Element) {
		back.Style(s.Padding(dialogInset), s.Background(s.RGBA(0, 0, 0, .4)), dimBehind(overSpring))
		panel.Style(a.comesFrom(ui.Untrack(size.Get)), s.Shadow(s.BoxShadow{Y: 12, Blur: 40, Color: s.RGBA(0, 0, 0, .25)}))
		body(panel)
	})
}

func (a *App) dialogs() {
	ui.DynamicOn(a.dialog.Get, func(q *dialog) {
		if q == nil {
			return
		}
		open := ui.NewSignal(true)
		ui.Watch(open.Get, func(on, _ bool) {
			if !on && a.dialog.Peek() == q {
				a.dialog.Set(nil)
			}
		})
		a.centered(open, func(panel ui.Element) { a.dialogBody(q, panel) })
	})
}

func (a *App) dialogBody(q *dialog, panel ui.Element) {
	size := ui.Current().Size()
	value := ui.NewSignal(q.value)
	done := func() {
		v := strings.TrimSpace(value.Peek())
		if q.input && v == "" {
			return
		}
		a.dialog.Set(nil)
		if q.submit != nil {
			q.submit(v)
			return
		}
		go q.run(v)
	}
	tight := tightOver()
	panel.Label(q.title).Style(columnStyle, s.MinWidth(0), s.Padding(0), s.Radius(24), s.Background(tone.Sheet), s.BorderWidth(0), s.Overflow(s.Clip), overKeyboard(1), s.Gap(12),
		s.Width(func() s.Length { return s.Px(min(size.Get().Width-2*margin, 460)) })).Children(func() {
		ui.ScrollView().Style(s.Shrink(1)).Children(func() {
			column(s.Gap(12), s.PaddingX(24), s.PaddingBottom(4), s.PaddingTop(func() float32 {
				if tight() {
					return 8
				}
				return 24
			})).Children(func() {
				txt(q.title, font.Sheet, tone.Text).Role(ui.RoleHeading).Style(s.FontSize(titleSize()))
				if q.note != "" {
					txt(q.note, font.Line, tone.Text2)
				}
				if q.preview != "" {
					mono(q.preview, font.Command, tone.Text).Style(s.Padding(12), s.Radius(12), s.Background(tone.Well))
				}
				if w := q.why; w != nil {
					txt(w.body, font.Line, tone.Text2)
					a.settingBox(*w)
					txt(w.after, font.Line, tone.Text2)
				}
			})
		})
		if !q.input {
			panel.Focusable().TabStop(false).FocusRing(false)
		} else {
			column(s.NoShrink(true), s.Padding(8, 24, 0, 24)).Children(func() {
				pill("Name", "Name", value).ReturnKey(ui.ReturnDone).OnSubmit(done)
			})
		}
		row(s.Gap(8), s.Wrap(true), s.WrapReverse(true), s.NoShrink(true), s.PaddingX(24), s.PaddingTop(func() float32 {
			if tight() {
				return 8
			}
			return 16
		}), s.PaddingBottom(func() float32 {
			if tight() {
				return 10
			}
			return 20
		})).Children(func() {
			half := func(words string) s.Attr {
				return s.Of(s.Grow(1), s.Basis(func() s.Length { return s.Px(a.pill(words)) }))
			}
			if q.why == nil || q.ok != "OK" {
				button("Cancel", lookPlain, func() { a.dialog.Set(nil) }).Style(half("Cancel"))
			}
			look := lookMain
			if q.risky {
				look = lookDanger
			}
			button(q.ok, look, done).Style(half(q.ok)).Disabled(func() bool { return q.input && strings.TrimSpace(value.Get()) == "" })
		})
	})
}

func (a *App) settingBox(w whyNot) {
	text := strings.Join(w.setting, "\n")
	clip := text
	if w.after != "" {
		clip = strings.TrimSuffix(strings.TrimPrefix(w.setting[len(w.setting)-1], "allow = [..., "), "]")
	}
	a.codeBox(text, clip)
}

func (a *App) codeBox(text, clip string) {
	row(s.Radius(12), s.Background(tone.Well), s.Padding(4, 4, 4, 16), s.Gap(8)).Children(func() {
		mono(text, font.Command, tone.Text).Selectable().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.PaddingY(10))
		tap("Copy", func() { a.copy(clip) }).Style(s.Size(s.Px(48)), s.Radius(24), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			Icon("copy", 19, tone.Text2)
		})
	})
}

func (a *App) copy(text string) {
	if a.Hooks.Copy == nil {
		return
	}
	a.Hooks.Copy(text)
	a.say("Copied", nil)
}

func pill(label, hint string, value *ui.Signal[string]) *ui.TextInputElement {
	var in *ui.TextInputElement
	box := row(s.MinHeight(52), s.NoShrink(true), s.Radius(12), s.Background(tone.Fill))
	overKeys(box)
	box.Children(func() {
		in = pillText(label, hint, value)
		in.Style(s.PaddingX(20))
	})
	return in
}

func pillText(label, hint string, value *ui.Signal[string]) *ui.TextInputElement {
	in := ui.TextInputBase(value).Placeholder(hint).Autocorrect(false).Capitalize(ui.CapitalizeNone)
	in.Label(label).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(inputHeight(52)), s.PaddingY(10), s.Font(UIFont), s.FontSize(textSize(font.Body)), s.TextColor(tone.Text), s.PlaceholderColor(tone.Text3))
	return in
}
