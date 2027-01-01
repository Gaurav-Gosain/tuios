package locate

import (
	"slices"
	"strconv"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/dialog"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/diffview"
)

// Width is the width of the list, in DIPs.
const Width = 880

const (
	rowH    = 44
	listMax = 352
	codeH   = 20
	around  = 4
)

var (
	scrim  = s.Of(s.Background(theme.Scrim), s.Justify(s.Start))
	card   = s.Of(s.MaxWidth(s.Percent(94)), s.Radius(dialog.Radius), s.Background(theme.Raised), s.BorderWidth(1), s.BorderColor(theme.Line2), s.Overflow(s.Clip), s.TextColor(theme.Text))
	head   = s.Of(s.Direction(s.Horizontal), s.Height(56), s.Padding(0, 20), s.Gap(12), s.Align(s.Center), s.NoShrink(true), s.BorderWidth(0, 0, 1, 0), s.BorderColor(theme.Line))
	input  = s.Of(s.Grow(1), s.MinWidth(0), s.FontSize(16), s.TextColor(theme.Text), s.PlaceholderColor(theme.Text3))
	facts  = s.Of(s.Direction(s.Horizontal), s.Height(36), s.Padding(0, 20), s.Gap(10), s.Align(s.Center), s.NoShrink(true))
	mono   = s.Of(s.Font(dialog.Mono), s.FontSize(12.5), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
	quiet  = s.Of(s.FontSize(12.5), s.TextColor(theme.Text3), s.SingleLine(true), s.NoShrink(true))
	rowBox = s.Of(s.Height(rowH), s.Padding(0, 14), s.Gap(1), s.Justify(s.Center), s.Radius(8), s.Cursor(s.CursorPointer))
	sample = s.Of(s.FontSize(12), s.TextColor(theme.Text3), s.SingleLine(true), s.Ellipsis("…"))
	code   = s.Of(s.Margin(0, 20, 16, 20), s.Padding(10, 0), s.Radius(8), s.Background(theme.Well), s.BorderWidth(1), s.BorderColor(theme.Line), s.Overflow(s.Clip), s.NoShrink(true),
		s.Height(codeH*(2*around+1)+22))
	codeRow = s.Of(s.Height(codeH), s.Padding(0, 14), s.Font(dialog.Mono), s.FontSize(12.5), s.SingleLine(true), s.NoShrink(true))
	foot    = s.Of(s.Direction(s.Horizontal), s.Height(42), s.Padding(0, 20), s.Gap(16), s.Align(s.Center), s.NoShrink(true), s.BorderWidth(1, 0, 0, 0), s.BorderColor(theme.Line))
	keyCap  = s.Of(s.FontSize(11.5), s.FontWeight(s.Medium), s.Padding(2, 6), s.Radius(5), s.Background(theme.Fill), s.TextColor(theme.Text2), s.SingleLine(true))
)

// View makes the list. Call it once in the window's view.
func (p *Panel) View() {
	win := ui.Current().Size()
	ui.Watch(p.Open.Get, func(open, _ bool) {
		if !open {
			p.reset()
		}
	})
	ui.DialogBase(p.Open, func(backdrop, panel ui.Element) {
		backdrop.Style(scrim, theme.MotionScrimStyle(), s.PaddingTop(func() float32 { return max(win.Get().Height*0.1, 40) }))
		panel.Style(card, s.Width(Width), theme.MotionSheetStyle()).Label("Find locations from a command")
		p.body()
	})
}

func (p *Panel) body() {
	win := ui.Current().Size()
	rows := ui.NewMemoFunc(func() []Row {
		all, q := p.Rows.Get(), p.Query.Get()
		if p.Asking.Get() {
			return nil
		}
		return Filter(all, q)
	}, nil)
	ui.Watch(p.Query.Get, func(_, _ string) {
		if !p.Asking.Peek() {
			p.first()
		}
	})
	ui.Watch(func() int { return len(p.Rows.Get()) }, func(_, _ int) { p.shown = Filter(p.Rows.Peek(), p.Query.Peek()) })
	ui.Row().Style(head, s.BorderColor(func() s.Color {
		if p.Asking.Get() {
			return s.Transparent
		}
		return theme.Line()
	})).Children(func() {
		say := func() string {
			if p.Asking.Get() {
				return "Type a command that prints places, such as rg -n TODO"
			}
			return "Filter the locations"
		}
		in := ui.TextInputBase(p.Query).Placeholder(say)
		in.Style(input).Label(say).FocusRing(false).AutoFocus()
		in.OnKey(p.key)
	})
	ui.Show(func() bool { return !p.Asking.Get() }, func() { p.results(rows, func() float32 { return win.Get().Height }) })
	ui.Row().Style(foot).Children(func() {
		ui.DynamicOn(p.Asking.Get, func(asking bool) {
			if asking {
				keys("↵", "Run", p.Accept)
				keys("Esc", "Close", p.Close)
				return
			}
			keys("↵", "Open in the editor", p.Accept)
			keys("Ctrl R", "Run again", p.Again)
			keys("Esc", "Close", p.Close)
		})
	})
}

func (p *Panel) key(ev ui.KeyEvent) bool {
	switch {
	case ev.Key == ui.KeyEnter && ev.Mods == 0:
		p.Accept()
	case ev.Key == ui.KeyDown, ev.Key == ui.KeyN && ev.Mods == ui.Ctrl:
		p.Move(1)
	case ev.Key == ui.KeyUp, ev.Key == ui.KeyP && ev.Mods == ui.Ctrl:
		p.Move(-1)
	case ev.Key == ui.KeyPageDown:
		p.Move(8)
	case ev.Key == ui.KeyPageUp:
		p.Move(-8)
	case ev.Key == ui.KeyR && ev.Mods == ui.Ctrl:
		p.Again()
	default:
		return false
	}
	return true
}

func (p *Panel) results(rows *ui.Memo[[]Row], win func() float32) {
	ui.Row().Style(facts).Children(func() {
		ui.Text(p.Title).Style(mono, s.TextColor(theme.Text2))
		ui.Text(p.State).Style(quiet)
	})
	ui.Show(func() bool { return len(rows.Get()) == 0 }, func() {
		ui.Text(func() string {
			switch {
			case len(p.Rows.Get()) > 0:
				return "No location matches."
			case p.State.Get() == "running":
				return "The command runs."
			}
			return "The command printed no locations."
		}).Style(s.Padding(8, 20, 24, 20), s.FontSize(13.5), s.TextColor(theme.Text3))
	})
	list := ui.List(rows, func(r Row) string { return r.key }, func(r Row, _ ui.ListRow) {
		on := func() bool { return p.Chosen.Get() == r.key }
		ui.Column().Style(rowBox, s.Background(func() s.Color {
			if on() {
				return theme.NavActive()
			}
			return s.Transparent
		})).Role(ui.RoleOption).Label(r.Label).AccessSelected(on).OnClick(func() {
			if p.Chosen.Peek() == r.key {
				p.Accept()
				return
			}
			p.choose(r.key)
		}).Children(func() {
			ui.Text(r.Label).Style(mono, s.TextColor(theme.Text))
			if r.Text != "" {
				ui.Text(r.Text).Style(sample)
			}
		})
	})
	list.Style(s.Width(s.Fill), s.Padding(0, 6, 8, 6), s.NoShrink(true), s.Height(func() float32 {
		n := float32(len(rows.Get()))
		if n == 0 {
			return 0
		}
		return min(n*rowH+8, listMax, max(win()-500, 2*rowH))
	})).Label("Locations")
	ui.Watch(p.Chosen.Get, func(key, _ string) {
		if i := slices.IndexFunc(p.shown, func(r Row) bool { return r.key == key }); i >= 0 {
			list.Reveal(i, 0, rowH)
		}
	})
	ui.Show(func() bool { return len(rows.Get()) > 0 }, func() {
		ui.Dynamic(func() { p.preview(p.Preview.Get(), p.Chosen.Get()) })
	})
}

func (p *Panel) preview(v Preview, chosen string) {
	i := slices.IndexFunc(p.shown, func(r Row) bool { return r.key == chosen })
	ui.Column().Style(code).Children(func() {
		if v.Problem != "" {
			ui.Text(v.Problem).Style(s.Padding(4, 14), s.FontSize(13), s.TextColor(theme.Text3))
			return
		}
		if i < 0 || len(v.Lines) == 0 {
			return
		}
		hit := p.shown[i].Hit.Line
		const height = 2*around + 1
		to := min(max(hit-around, 1)+height-1, len(v.Lines))
		from := max(to-height+1, 1)
		text := make([]string, 0, height)
		for _, l := range v.Lines[from-1 : to] {
			text = append(text, printable(l))
		}
		marks := diffview.Highlight(v.Path, text)
		width := len(strconv.Itoa(to))
		for n, l := range text {
			look := s.Of()
			if from+n == hit {
				look = s.Of(s.Background(theme.AccentSoft))
			}
			num := strconv.Itoa(from + n)
			spans := []ui.Span{{Text: strings.Repeat(" ", width-len(num)) + num + "  ", Style: s.Of(s.TextColor(theme.Text4()))}}
			var sp []diffview.Span
			if n < len(marks) {
				sp = marks[n]
			}
			ui.Spans(append(spans, colored(l, sp)...)).Style(codeRow, look)
		}
	})
}

func colored(l string, marks []diffview.Span) []ui.Span {
	var out []ui.Span
	at := 0
	for _, m := range marks {
		if m.Start < at || m.End > len(l) || m.End <= m.Start {
			continue
		}
		if m.Start > at {
			out = append(out, ui.Span{Text: l[at:m.Start]})
		}
		out = append(out, ui.Span{Text: l[m.Start:m.End], Style: s.Of(s.TextColor(theme.SyntaxColor(m.Class)))})
		at = m.End
	}
	if at < len(l) {
		out = append(out, ui.Span{Text: l[at:]})
	}
	return out
}

func printable(l string) string {
	if len(l) > 512 {
		l = strings.ToValidUTF8(l[:512], "")
	}
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r >= 0x7f && r < 0xa0 {
			return ' '
		}
		return r
	}, l)
}

func keys(k, what string, fn func()) {
	ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center), s.NoShrink(true), s.Radius(6), s.Padding(4, 6), s.Margin(0, -6), s.Cursor(s.CursorPointer), theme.ButtonHover()).
		Role(ui.RoleButton).Focusable().KeepFocus().Label(what).OnClick(fn).Children(func() {
		ui.Text(k).Style(keyCap)
		ui.Text(what).Style(quiet)
	})
}
