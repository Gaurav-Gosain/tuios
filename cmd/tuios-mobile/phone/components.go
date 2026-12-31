package phone

import (
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const margin = appui.PhoneMargin

var (
	columnStyle = s.Of(s.Direction(s.Vertical), s.Align(s.Stretch))
	raisedStyle = s.Of(s.Background(tone.Raised), s.Shadow(s.BoxShadow{Y: 4, Blur: 12, Color: tone.Shadow.Alpha(0.55)}, s.BoxShadow{Y: 1, Blur: 3, Color: tone.Shadow.Alpha(0.4)}, s.BoxShadow{Y: 1, Color: tone.Edge, Inset: true}))
	cardStyle   = s.Of(columnStyle, raisedStyle, s.Radius(20), s.Overflow(s.Clip))
	pressStyle  = s.Of(s.Pressed(s.Background(tone.Fill2)), ui.Animate(colorMove))
	dimStyle    = s.Disabled(s.Opacity(0.72))
)

func entryReady() func() bool {
	c := ui.Current()
	shown := ui.NewSignal(false)
	afterFrame(func() { shown.Set(true) })
	return func() bool { return shown.Get() || c.Preferences().ReduceMotion }
}

func afterFrame(fn func()) {
	done := false
	ui.AfterFrame(func() {
		if !done {
			done = true
			fn()
		}
	})
}

func column(attrs ...s.Attr) ui.Element { return ui.Column().Style(columnStyle).Style(attrs...) }

func row(attrs ...s.Attr) ui.Element { return ui.Row().Style(s.Align(s.Center)).Style(attrs...) }

func tap[V ui.StringValue](label V, fn func()) ui.Element {
	return springy(ui.ButtonBase().Style(s.MinWidth(touch), s.MinHeight(touch), s.NoShrink(true), pressStyle, dimStyle).Label(label).OnClick(fn))
}

func iconButton(name, label string, fn func()) ui.Element {
	return tap(label, fn).Style(s.Size(s.Px(48)), s.Radius(controlRadius), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		if name == "x" {
			ui.Box().Style(s.Size(s.Px(32)), s.Radius(16), s.Background(tone.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() { Icon(name, 18, tone.Text2) })
			return
		}
		Icon(name, 22, tone.Text2)
	})
}

type look int

const (
	lookMain look = iota
	lookPlain
	lookDanger
	lookQuiet
)

func (k look) colors() (bg, fg s.Color) {
	switch k {
	case lookPlain:
		return tone.Fill, tone.Text
	case lookDanger:
		return tone.Fill, tone.Err
	case lookQuiet:
		return s.Transparent, tone.Text2
	}
	return tone.PrimBg, tone.PrimFg
}

const controlRadius = 16

func button[V ui.StringValue](label V, k look, fn func()) ui.Element {
	bg, fg := k.colors()
	el := tap(label, fn).Style(s.MinHeight(52), s.Radius(controlRadius), s.Padding(12, 20), s.Background(bg), s.Align(s.Center), s.Justify(s.Center), s.Pressed(s.Background(bg))).Children(func() {
		txt(label, font.Button, fg).Style(s.TextAlign(s.Center))
	})
	if k == lookMain {
		inactive := s.LightDark(s.RGB(103, 103, 118), s.RGB(151, 151, 170))
		el.DimDisabled(false).Style(s.Disabled(s.Opacity(1), s.Background(inactive)))
		withMark(el, MarkMain)
	}
	return el
}

func section[V ui.StringValue](label string, count V) ui.Element {
	words := func() string { return strings.TrimSpace(wordsOf(label) + " " + wordsOf(count)) }
	return row(s.Gap(8), s.Padding(24, 0, 8, 0)).Role(ui.RoleHeading).Label(words).Children(func() {
		txt(label, font.Section, tone.Text2).AccessHidden(true)
		txt(count, font.Section, tone.Text3).Style(s.FontFeatures("cv11, ss01, tnum")).ContentTransition(rolls).AccessHidden(true)
	})
}

func wordsOf[V ui.StringValue](v V) string {
	switch v := any(v).(type) {
	case string:
		return v
	case func() string:
		return v()
	case interface{ Get() string }:
		return v.Get()
	}
	return ""
}

func readsAs[V ui.StringValue](el ui.Element, words V) ui.Element {
	return el.Role(ui.RoleText).Label(words)
}

func forHowLong(now time.Time, since int64) string {
	switch d := now.Sub(time.Unix(0, since)); {
	case since <= 0:
		return ""
	case d < time.Minute:
		return "for less than a minute"
	case d < time.Hour:
		return "for " + plural(int(d.Minutes()), "minute", "minutes")
	default:
		return "for " + plural(int(d.Hours()), "hour", "hours")
	}
}

func inWords(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(p string) bool { return p == "" }), ", ")
}

func card(content func()) ui.Element { return column(cardStyle).Children(content) }

func hairline(inset float32) {
	ui.Box().Style(s.Height(1), s.NoShrink(true), s.MarginLeft(inset), s.Background(tone.Line))
}

type item struct {
	Icon      string
	Name      func() string
	Line      func() string
	Value     func() string
	Dot       func() s.Color
	Tap       func()
	First     bool
	NoChevron bool
	Danger    bool
	Path      bool
}

func fixed(v string) func() string { return func() string { return v } }

func (it item) show() ui.Element {
	if !it.First {
		hairline(48)
	}
	words := func() string {
		w := it.Name()
		if it.Line != nil && it.Line() != "" {
			w += ", " + it.Line()
		}
		if it.Value != nil && it.Value() != "" {
			w += ", " + it.Value()
		}
		return w
	}
	return tap(words, it.Tap).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.Padding(10, 16), s.MinHeight(52)).Children(func() {
		sign, name := tone.Text2, tone.Text
		if it.Danger {
			sign, name = tone.Err, tone.Err
		}
		Icon(it.Icon, 20, sign)
		column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
			label := line(it.Name, font.Name, name).Style(s.FontWeight(500))
			if it.Line == nil && it.Value == nil {
				label.Style(s.MaxLines(3))
			}
			if it.Line != nil {
				ui.Show(func() bool { return it.Line() != "" }, func() {
					if it.Path {
						pathLine(it.Line, font.Line, tone.Text2)
						return
					}
					txt(it.Line, font.Line, tone.Text2).Style(s.MaxLines(2))
				})
			}
		})
		if it.Value != nil {
			line(it.Value, font.Line, tone.Text2).Style(s.MaxWidth(s.Percent(40)))
		}
		if it.Dot != nil {
			ui.Box().Style(s.Size(s.Px(8)), s.Radius(4), s.NoShrink(true), s.Background(it.Dot))
		}
		if !it.NoChevron {
			Icon("chevron-right", 18, tone.Text3)
		}
	})
}

func field(value *ui.Signal[string], hint, icon string) *ui.TextInputElement {
	var in *ui.TextInputElement
	box := row(s.MinHeight(48), s.NoShrink(true), s.Radius(12), s.Background(tone.Fill), s.PaddingLeft(16), s.Gap(12))
	overKeys(box)
	box.Children(func() {
		if icon != "" {
			Icon(icon, 19, tone.Text3)
		}
		in = ui.TextInputBase(value).Placeholder(hint).ReturnKey(ui.ReturnSearch)
		in.Label(hint).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(inputHeight(48)), s.PaddingY(10), s.Font(UIFont), s.FontSize(textSize(font.Body)), s.TextColor(tone.Text), s.PlaceholderColor(tone.Text3))
		ui.Show(func() bool { return value.Get() != "" }, func() {
			tap("Clear", func() { value.Set("") }).Style(s.Size(s.Px(48)), s.Radius(24), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				Icon("x", 18, tone.Text2)
			})
		}, func() {
			ui.Box().Style(s.Width(16))
		})
	})
	return in
}

func switchFace(on func() bool) {
	const (
		width  = 52
		height = 32
		inset  = 3
		thumb  = height - 2*inset
	)
	at := ui.AnimateTo(func() float32 {
		if on() {
			return width - height
		}
		return 0
	}, overSpring)
	pick := func(yes, no s.Color) func() s.Color {
		return func() s.Color {
			if on() {
				return yes
			}
			return no
		}
	}
	off := s.LightDark(s.RGB(125, 125, 137), s.RGB(137, 137, 151))
	ui.Box().Style(s.Width(width), s.Height(height), s.NoShrink(true), s.Radius(height/2), ui.Animate(colorMove), s.Background(pick(tone.PrimBg, off))).Children(func() {
		ui.Box().Style(s.Position(s.Absolute), s.Top(inset), s.Left(inset), ui.LivePose(ui.AnimatedPose{X: at}), s.Size(s.Px(thumb)), s.Radius(thumb/2), s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: tone.Shadow}), s.Background(pick(tone.PrimFg, tone.White)))
	})
}

type mark struct {
	bg, fg s.Color
	brand  string
	scale  float32
	ring   bool
}

var (
	markClaude = mark{bg: s.Hex("#d97757"), fg: s.Hex("#ffffff"), brand: "claude", scale: 0.66}
	markCodex  = mark{bg: s.Hex("#ffffff"), fg: s.Hex("#0c0c0e"), brand: "openai", scale: 0.62, ring: true}
	markGemini = mark{bg: s.Hex("#1d2433"), fg: s.Hex("#8ab4ff"), brand: "googlegemini", scale: 0.62}
	markOther  = mark{bg: s.Hex("#2a2a2e"), fg: s.Hex("#e6e6e9"), scale: 0.6}
	markRing   = s.RGBA(0, 0, 0, 0.10)
)

func markOf(harness string) mark {
	h := strings.ToLower(harness)
	switch {
	case strings.Contains(h, "claude"):
		return markClaude
	case strings.Contains(h, "codex"), strings.Contains(h, "openai"):
		return markCodex
	case strings.Contains(h, "gemini"):
		return markGemini
	}
	return markOther
}

func initial(harness string) string {
	if h := strings.ToLower(harness); h == "" || h == "shell" || slices.Contains(shells, h) {
		return ""
	}
	r, _ := utf8.DecodeRuneInString(harness)
	return string(unicode.ToUpper(r))
}

func tile(harness string, size float32, state lamp, under s.Color) ui.Element {
	return tileDone(harness, size, state, under, time.Time{})
}

func (a *App) tileOf(r Route, harness string, size float32, state lamp, under s.Color) ui.Element {
	return tileDone(harness, size, state, under, a.finished(r, state))
}

func tileDone(harness string, size float32, state lamp, under s.Color, done time.Time) ui.Element {
	m := markOf(harness)
	return ui.Box().Style(s.Size(s.Px(size)), s.NoShrink(true)).Children(func() {
		ui.Box().Style(s.Size(s.Px(size)), s.Radius(appui.TileRadius(size)), s.Background(m.bg), s.Align(s.Center), s.Justify(s.Center), s.When(m.ring, s.BorderWidth(1), s.BorderColor(markRing))).Children(func() {
			g := size * m.scale
			if svg := brand(m.brand); m.brand != "" && svg != nil {
				ui.Icon(svg).Style(s.Size(s.Px(g)), s.TextColor(m.fg))
			} else if letter := initial(harness); letter != "" {
				ui.Text(letter).Style(s.Font(UIFont), s.FontSize(size*0.5), s.LineHeight(1), s.FontWeight(600), s.TextColor(m.fg)).AccessHidden(true)
			} else {
				ui.Icon(icon("terminal")).Style(s.Size(s.Px(g)), s.TextColor(m.fg))
			}
		})
		if state != lampOff {
			d := appui.StateDot(size)
			ui.Box().Style(s.Position(s.Absolute), s.Top(-3), s.Right(-3), s.Size(s.Px(d+4)), s.Radius((d+4)/2), s.Background(under), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				if state == lampWork {
					breathes(d, state.color())
					return
				}
				if state == lampOk && !done.IsZero() {
					checks(d, under, done)
					return
				}
				state.sign(d, under)
			})
		}
	})
}

type lamp int

const (
	lampOff lamp = iota
	lampNeed
	lampWork
	lampOk
	lampErr
	lampAway
)

func (l lamp) color() s.Color {
	switch l {
	case lampNeed:
		return tone.Need
	case lampWork:
		return tone.Work
	case lampOk:
		return tone.Ok
	case lampErr:
		return tone.Err
	}
	return tone.Text3
}

func (l lamp) sign(d float32, under s.Color) {
	mark := ui.Box().Style(s.Size(s.Px(d)), s.Radius(d/2), s.Background(l.color()))
	if l == lampOk {
		return
	}
	mark.Draw(func(p *ui.Painter, r ui.Rect) {
		x, y := r.X+d/2, r.Y+d/2
		bar := func(at, length float32) {
			w := max(1.25, d*0.14)
			p.Fill(ui.Rect{X: x - w/2, Y: y + at*d, W: w, H: length * d}, under, w/2)
		}
		switch l {
		case lampNeed:
			bar(-0.31, 0.38)
			bar(0.16, 0.15)
		case lampErr:
			h := d * 0.18
			var cross ui.Path
			cross.MoveTo(x-h, y-h).LineTo(x+h, y+h).MoveTo(x+h, y-h).LineTo(x-h, y+h).Cap(ui.RoundCap)
			p.StrokePath(&cross, max(1.25, d*0.14), under)
		case lampAway:
			p.Fill(ui.Rect{X: x - d*0.22, Y: y - d*0.07, W: d * 0.44, H: d * 0.14}, under, d*0.07)
		}
	})
}

func lampOf(r Row) lamp {
	switch {
	case r.State == dc.AgentErrored || r.Item != nil && r.Item.Kind == dc.AttentionErrored:
		return lampErr
	case r.State == dc.AgentNeedsInput || r.Item != nil && appui.NeedsItem(r.Item):
		return lampNeed
	case r.State == dc.AgentWorking:
		return lampWork
	case r.State == dc.AgentUnknown:
		return lampOff
	}
	return lampOk
}
