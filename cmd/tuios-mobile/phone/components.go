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

// margin is the space beside the content of a screen.
const margin = appui.PhoneMargin

var (
	columnStyle = s.Of(s.Direction(s.Vertical), s.Align(s.Stretch))
	// raisedStyle lifts a card, a bar or a menu off what is under it. Depth is a
	// lighter color and a soft shadow, never a line around it.
	raisedStyle = s.Of(s.Background(tone.Raised), s.Shadow(s.BoxShadow{Y: 12, Blur: 32, Color: tone.Shadow}, s.BoxShadow{Y: 2, Blur: 6, Color: tone.Shadow.Alpha(0.5)}, s.BoxShadow{Y: 1, Color: tone.Edge, Inset: true}))
	cardStyle   = s.Of(columnStyle, raisedStyle, s.Radius(appui.CardRadius), s.Overflow(s.Clip))
	pressStyle  = s.Of(s.Pressed(s.Background(tone.Fill2)), ui.Animate(colorMove))
	dimStyle    = s.Disabled(s.Opacity(0.45))
)

// afterFrame runs fn one time, after the next frame. ui.AfterFrame runs its
// function after every frame.
func afterFrame(fn func()) {
	done := false
	ui.AfterFrame(func() {
		if !done {
			done = true
			fn()
		}
	})
}

// column is a column whose children take its width.
func column(attrs ...s.Attr) ui.Element { return ui.Column().Style(columnStyle).Style(attrs...) }

// row is a row whose children are centered across it.
func row(attrs ...s.Attr) ui.Element { return ui.Row().Style(s.Align(s.Center)).Style(attrs...) }

// tap is what every touchable part stands on: 44 pt or more each way, a name
// for screen readers, and a face that shows the touch at once.
func tap[V ui.StringValue](label V, fn func()) ui.Element {
	return springy(ui.ButtonBase().Style(s.MinWidth(touch), s.MinHeight(touch), s.NoShrink(true), pressStyle, dimStyle).Label(label).OnClick(fn))
}

// iconButton is a button with an icon alone. It has no face until a touch, so
// that it does not draw the eye.
func iconButton(name, label string, fn func()) ui.Element {
	return tap(label, fn).Style(s.Size(s.Px(48)), s.Radius(controlRadius), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		Icon(name, 22, tone.Text2)
	})
}

// look is how a button looks: one Main button for each screen at most.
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

// controlRadius is the corner of a button.
const controlRadius = 17

// button is a button with a label, 52 pt high. A long label takes a second
// line.
func button[V ui.StringValue](label V, k look, fn func()) ui.Element {
	bg, fg := k.colors()
	el := tap(label, fn).Style(s.MinHeight(52), s.Radius(controlRadius), s.Padding(12, 20), s.Background(bg), s.Align(s.Center), s.Justify(s.Center), s.Pressed(s.Background(bg))).Children(func() {
		txt(label, font.Button, fg).Style(s.TextAlign(s.Center))
	})
	if k == lookMain {
		withMark(el, MarkMain)
	}
	return el
}

// section is the label over a group of rows, with its count when it has one.
func section[V ui.StringValue](label string, count V) ui.Element {
	words := func() string { return strings.TrimSpace(wordsOf(label) + " " + wordsOf(count)) }
	return row(s.Gap(6), s.Padding(24, 0, 8, 0)).Role(ui.RoleHeading).Label(words).Children(func() {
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

// card is a raised group.
func card(content func()) ui.Element { return column(cardStyle).Children(content) }

// hairline is a line between rows, that starts inset from the left.
func hairline(inset float32) {
	ui.Box().Style(s.Height(1), s.NoShrink(true), s.MarginLeft(inset), s.Background(tone.Line))
}

// item is a row of a card: an icon, a name, a line under it, and what is at its
// end. Name and Line may follow signals.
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
	// Path says that Line is a path. It stays on one line and is cut in its
	// middle.
	Path bool
}

func fixed(v string) func() string { return func() string { return v } }

func (it item) show() ui.Element {
	if !it.First {
		hairline(52)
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
	return tap(words, it.Tap).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(14), s.Padding(10, 14, 10, 18), s.MinHeight(56)).Children(func() {
		sign, name := tone.Text2, tone.Text
		if it.Danger {
			sign, name = tone.Err, tone.Err
		}
		Icon(it.Icon, 20, sign)
		column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(1)).Children(func() {
			line(it.Name, font.Name, name)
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
			line(it.Value, font.Line, tone.Text3)
		}
		if it.Dot != nil {
			ui.Box().Style(s.Size(s.Px(8)), s.Radius(4), s.NoShrink(true), s.Background(it.Dot))
		}
		if !it.NoChevron {
			Icon("chevron-right", 18, tone.Text3)
		}
	})
}

// field is a one line text field in a pill, with a button that clears it.
func field(value *ui.Signal[string], hint, icon string) *ui.TextInputElement {
	var in *ui.TextInputElement
	box := row(s.MinHeight(48), s.NoShrink(true), s.Radius(24), s.Background(tone.Fill), s.PaddingLeft(16), s.Gap(10))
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

// mark is how the tile of an agent looks.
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

// initial is the letter on the tile of a program without a sign of its own.
func initial(harness string) string {
	if h := strings.ToLower(harness); h == "" || h == "shell" || slices.Contains(shells, h) {
		return ""
	}
	r, _ := utf8.DecodeRuneInString(harness)
	return string(unicode.ToUpper(r))
}

// tile is the sign of an agent, with the dot of its state at the top right.
// under is the color of what the tile is on.
func tile(harness string, size float32, state lamp, under s.Color) ui.Element {
	return tileDone(harness, size, state, under, time.Time{})
}

// tileOf is the tile of the agent at r. It draws a check when the agent
// finishes its work.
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
				ui.Box().Style(s.Size(s.Px(d)), s.Radius(d/2), s.Background(state.color()))
			})
		}
	})
}

// lamp is the color of a state.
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
