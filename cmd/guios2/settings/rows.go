package settings

import (
	"slices"
	"strconv"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/dialog"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/menu"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
)

type page struct {
	id     string
	title  func() string
	sub    string
	icon   *ui.SVG
	groups func(w *Window) []group
}

type group struct {
	title, detail string
	words         string
	head          func()
	rows          []row
}

type row struct {
	label, detail string
	words         string
	mono          bool
	control       func()
}

func find(id string) *page {
	for i := range pages {
		if pages[i].id == id {
			return &pages[i]
		}
	}
	return nil
}

var (
	groupBox    = s.Of(s.Width(s.Fill), s.Gap(8))
	groupTitle  = s.Of(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(theme.Text2), s.SingleLine(true))
	groupDetail = s.Of(s.FontSize(12.5), s.TextColor(theme.Text3), s.LineHeight(1.45), s.Margin(-4, 0, 2, 0))
	rowsCard    = s.Of(s.Width(s.Fill), s.Radius(10), s.Background(theme.Well), s.BorderWidth(1), s.BorderColor(theme.Line), s.Overflow(s.Clip))
	rowBox      = s.Of(s.Direction(s.Horizontal), s.Width(s.Fill), s.MinHeight(RowH), s.Padding(9, 16), s.Gap(16), s.Align(s.Center))
	rowDivider  = s.Of(s.Height(1), s.Background(theme.Line))
	rowText     = s.Of(s.Grow(1), s.MinWidth(0), s.Gap(3))
	rowLabel    = s.Of(s.FontSize(13.5), s.FontWeight(s.Medium))
	rowDetail   = s.Of(s.Width(s.Fill), s.FontSize(12.5), s.TextColor(theme.Text3), s.LineHeight(1.4))
	rowMono     = s.Of(s.FontSize(12), s.Font(dialog.Mono), s.TextColor(theme.Text3), s.SingleLine(true), s.Ellipsis("…"))
	rowControl  = s.Of(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center), s.NoShrink(true))
	selectBtn   = s.Of(s.Direction(s.Horizontal), s.Height(30), s.Padding(0, 8, 0, 12), s.Gap(6), s.Radius(8), s.Align(s.Center),
		s.FontSize(13), s.Background(theme.Fill), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.Surface)),
		s.Focused(s.BorderColor(s.Palette.Accent)), s.BorderWidth(1), s.BorderColor(s.Transparent))
	valueText = s.Of(s.FontSize(12.5), s.TextColor(theme.Text2), s.Width(44), s.SingleLine(true), s.FontFeatures("tnum"))
)

func (w *Window) group(g group) {
	ui.Column().Style(groupBox).Children(func() {
		if g.title != "" {
			ui.Text(g.title).Style(groupTitle)
		}
		if g.detail != "" {
			ui.Text(g.detail).Style(groupDetail)
		}
		if g.head != nil {
			g.head()
		}
		if len(g.rows) == 0 {
			return
		}
		win := ui.Current().Size()
		compact := s.Dynamic(func() s.Attr {
			if win.Get().Width < 660 {
				return s.Of(s.Direction(s.Vertical), s.Align(s.Stretch), s.Gap(8), s.Padding(10))
			}
			return s.Attr{}
		})
		ui.Column().Style(rowsCard).Children(func() {
			for i, r := range g.rows {
				if i > 0 {
					ui.Box().Style(rowDivider)
				}
				ui.Row().Style(rowBox, compact).Children(func() {
					ui.Column().Style(rowText).Children(func() {
						ui.Text(r.label).Style(rowLabel)
						switch {
						case r.detail == "":
						case r.mono:
							ui.Text(r.detail).Style(rowMono)
						default:
							ui.Text(r.detail).Style(rowDetail)
						}
					})
					if r.control != nil {
						ui.Row().Style(rowControl).Children(r.control)
					}
				})
			}
		})
	})
}

func bind[T comparable](w *Window, field func(*settings.Settings) *T) *ui.Signal[T] {
	read := func(v settings.Settings) T { return *field(&v) }
	sig := ui.NewSignal(read(w.d.Settings.Peek()))
	ui.Watch(func() T { return read(w.d.Settings.Get()) }, func(v, _ T) { sig.Set(v) })
	ui.Watch(sig.Get, func(v, _ T) {
		if read(w.d.Settings.Peek()) != v {
			w.update(func(s *settings.Settings) { *field(s) = v })
		}
	})
	return sig
}

func toggle(w *Window, label string, field func(*settings.Settings) *bool) func() {
	return func() { ui.Switch(bind(w, field), "").Label(label) }
}

type opt[T comparable] struct {
	v     T
	label string
}

func opts(values []string, labels ...string) []opt[string] {
	out := make([]opt[string], len(values))
	for i, v := range values {
		out[i] = opt[string]{v, labels[i]}
	}
	return out
}

func choose[T comparable](w *Window, label string, field func(*settings.Settings) *T, choices func() []opt[T]) func() {
	return func() { chooseSig(bind(w, field), label, choices) }
}

func chooseSig[T comparable](sig *ui.Signal[T], label string, choices func() []opt[T]) {
	shown := func() string {
		v := sig.Get()
		for _, o := range choices() {
			if o.v == v {
				return o.label
			}
		}
		return ""
	}
	ui.Row().Style(selectBtn).Focusable().Role(ui.RoleButton).Label(label).Menu(menu.Of(func(m *ui.Menu) {
		cur := sig.Peek()
		for _, o := range choices() {
			m.Item(o.label).Checked(o.v == cur).OnClick(func() { sig.Set(o.v) })
		}
	})).Children(func() {
		ui.Text(shown).Style(s.SingleLine(true))
		ui.Icon(iconChevron).Style(s.Width(13), s.Height(13), s.TextColor(theme.Text3), s.NoShrink(true))
	})
}

func segments(w *Window, label string, field func(*settings.Settings) *string, values []string, labels ...string) func() {
	return func() {
		cur := bind(w, field)
		idx := ui.NewSignal(max(slices.Index(values, cur.Peek()), 0))
		ui.Watch(cur.Get, func(v, _ string) {
			if i := slices.Index(values, v); i >= 0 {
				idx.Set(i)
			}
		})
		ui.Watch(idx.Get, func(i, _ int) { cur.Set(values[i]) })
		ui.Segmented(idx, labels...).Label(label)
	}
}

func slide(w *Window, label string, field func(*settings.Settings) *float32, lo, hi, step float64, show func(float32) string) func() {
	return func() {
		cur := bind(w, field)
		v := ui.NewSignal(float64(cur.Peek()))
		ui.Watch(cur.Get, func(x, _ float32) {
			if float32(v.Peek()) != x {
				v.Set(float64(x))
			}
		})
		ui.Watch(v.Get, func(x, _ float64) {
			snapped := float32(lo + float64(int((x-lo)/step+0.5))*step)
			cur.Set(snapped)
		})
		ui.Slider(v, lo, hi).Style(s.Width(160)).Label(label)
		ui.Text(func() string { return show(cur.Get()) }).Style(valueText)
	}
}

func button(label string, run func()) func() {
	return func() { dialog.SecondaryButton(label, "", run) }
}

func buttonWhen(label string, enabled func() bool, run func()) func() {
	return func() {
		dialog.SecondaryButton(label, "", run).Disabled(func() bool { return !enabled() })
	}
}

func num(f float32) string { return strconv.FormatFloat(float64(f), 'f', -1, 32) }
