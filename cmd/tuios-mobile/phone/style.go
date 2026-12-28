package phone

import (
	"image/color"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

// Font families the app registers (RegisterFonts).
const (
	UIFont   = "tuios UI"
	MonoFont = "tuios Mono"
)

// tone holds the colours of the app. Each follows the light or the dark look
// of the window and the set of colours that the person picked (Settings.Colors)
// by itself, so no view reads the theme. themeOf says what each is.
var tone = struct {
	Ground, Pane, Raised, Sheet, Well s.Color
	Text, Text2, Text3                s.Color
	Line, Line2, Fill, Fill2, Sel     s.Color
	PrimBg, PrimFg, Accent            s.Color
	Need, Work, Err, Ok, Scrim        s.Color
	Shadow, Edge, White               s.Color
}{
	Ground: s.Palette.Background, Pane: s.Palette.Inverse, Raised: s.Palette.Surface, Sheet: s.Palette.Inverse,
	Text: s.Palette.Text, Text2: s.Palette.BorderStrong, Text3: s.Palette.TextMuted,
	PrimBg: s.Palette.Accent, PrimFg: s.Palette.AccentText, Accent: s.Palette.Accent,
	Need: s.Palette.Warning, Work: s.Palette.Accent, Err: s.Palette.Danger, Ok: s.Palette.Success,
	Well: both(appui.Light.Well, appui.Dark.Well),
	Line: both(appui.Light.Line, appui.Dark.Line), Line2: both(appui.Light.Line2, appui.Dark.Line2),
	Fill: both(appui.Light.Fill, appui.Dark.Fill), Fill2: both(appui.Light.Fill2, appui.Dark.Fill2), Sel: both(appui.Light.Sel, appui.Dark.Sel),
	Scrim:  both(appui.Light.Scrim, appui.Dark.Scrim),
	Shadow: s.LightDark(s.RGBA(46, 42, 80, 0.14), s.RGBA(0, 0, 0, 0.36)), Edge: s.LightDark(s.RGBA(255, 255, 255, 0), s.RGBA(255, 255, 255, 0.05)),
	White: s.RGB(255, 255, 255),
}

func both(light, dark color.Color) s.Color { return s.LightDark(col(light), col(dark)) }

func col(c color.Color) s.Color {
	n := color.NRGBAModel.Convert(c).(color.NRGBA)
	return s.RGBA(n.R, n.G, n.B, float32(n.A)/255)
}

// themeOf is the MyGo theme for the controls that the app takes from MyGo, and
// for the colours of tone.
func themeOf(grey, dark bool) *ui.Theme {
	t, k := ui.LightTheme(), appui.PhoneTokens(grey, dark)
	if dark {
		t = ui.DarkTheme()
	}
	t.Background, t.Surface, t.Inverse, t.InverseText = col(k.Ground), col(k.Raised), col(k.Pane), col(k.Text)
	t.Text, t.BorderStrong, t.TextMuted = col(k.Text), col(k.Text2), col(k.Text3)
	t.Border, t.Accent, t.AccentText = col(k.Line2), col(k.Accent), col(k.PrimFg)
	t.Danger, t.Warning, t.Success = col(k.Err), col(k.Need), col(k.Ok)
	t.Focus = col(k.Accent)
	t.Font, t.FontSize = UIFont, font.Body.Size
	return t
}

// font is the type of the app: names, buttons, fields and the text of an
// agent are Body, the line under a name is Line, and nothing is under Tab.
var font = struct {
	Title, Card, Sheet, Empty, Name, Body, Button, Line, Section, Small, Tab, Header, Command appui.Font
}{
	Title: appui.PhoneType.Title, Card: appui.Font{Size: 25, Line: 31, Weight: 600}, Sheet: appui.Font{Size: 22, Line: 28, Weight: 600},
	Empty: appui.Font{Size: 30, Line: 36, Weight: 400}, Name: appui.PhoneType.RowName, Body: appui.Font{Size: 17, Line: 25, Weight: 400},
	Button: appui.PhoneType.Button, Line: appui.PhoneType.RowLine, Section: appui.PhoneType.Section, Small: appui.PhoneType.Meta,
	Tab: appui.Font{Size: 11, Line: 14, Weight: 500}, Header: appui.Font{Size: 17, Line: 22, Weight: 600}, Command: appui.PhoneType.Command,
}

// touch is the least size of what a finger touches.
const touch = 44

const (
	leastScale = 0.85
	mostScale  = 2
	// largeText is the text size from which a name takes two lines in place
	// of dots.
	largeText = 1.25
	// cramped is the text size from which a low sheet has no room for the
	// actions beside its rows.
	cramped = 1.15
	// hugeText is the text size from which what stands side by side goes
	// under each other.
	hugeText = 1.5
)

// fewLetters reports whether a line across a page this wide holds only a few words
// at this text size.
func fewLetters(width, scale float32) bool { return width > 0 && width < 300*scale }

// textScale is how many times larger the person wants text, by the setting of
// the device. Call it in a view: what it returns follows the setting.
func textScale() func() float32 {
	c := ui.Current()
	return func() float32 { return min(max(c.Preferences().TextScale, leastScale), mostScale) }
}

// textSize is the size of f on this device. Titles are large already, so they
// grow less, and the words of the tabs a little.
func textSize(f appui.Font) func() float32 {
	scale := textScale()
	return func() float32 {
		by := scale()
		switch {
		case f.Size <= font.Tab.Size:
			by = min(by, 1.2)
		case f.Size >= font.Empty.Size:
			by = min(by, 1.3)
		}
		return f.Size + (by-1)*min(f.Size, 24)
	}
}

// face is the look of a text in a role of the type. Every text takes its size
// from here or from monoFace, never from a number.
func face(f appui.Font) s.Attr {
	return s.Of(s.Font(UIFont), s.FontSize(textSize(f)), s.LineHeight(f.Line/f.Size), s.FontWeight(f.Weight), s.FontFeatures("cv11, ss01"))
}

// monoFace is face in the font of the terminal.
func monoFace(f appui.Font) s.Attr {
	return s.Of(s.Font(MonoFont), s.FontSize(textSize(f)), s.LineHeight(f.Line/f.Size), s.FontWeight(f.Weight))
}

// shortLine keeps a text on one line that ends in dots. A large text takes two.
func shortLine() s.Attr {
	scale := textScale()
	large := func() bool { return scale() >= largeText }
	return s.Of(s.MinWidth(0), s.SingleLine(func() bool { return !large() }), s.MaxLines(func() int {
		if large() {
			return 2
		}
		return 1
	}))
}

// inputHeight is the height of a text field of one line, and least or more.
func inputHeight(least float32) func() s.Length {
	size := textSize(font.Body)
	return func() s.Length { return s.Px(max(least, size()*1.35+22)) }
}

// txt is a text in a role of the type. It wraps.
func txt[V ui.StringValue](v V, f appui.Font, c s.Color) ui.Element {
	el := ui.Text(v).Style(face(f), s.TextColor(c))
	if Drawn != nil {
		size := textSize(f)
		Drawn(el, func() string { return wordsOf(v) }, func() float32 { return size() * f.Line / f.Size })
	}
	return el
}

// Mark is what a part of a page is to the checks of the frames.
type Mark int

// The marks: a path, a name that must show whole, the main button of a page, the
// title of a page with nothing on it, and the line of a question over a page.
const (
	MarkPath Mark = iota
	MarkWhole
	MarkMain
	MarkEmpty
	MarkPill
	// MarkWide is a part that moves sideways.
	MarkWide
	// MarkPages is a part with pages side by side, of which one shows.
	MarkPages
)

// Marked, when set, gets the parts with a mark as they are made.
var Marked func(el ui.Element, as Mark)

func withMark(el ui.Element, as Mark) ui.Element {
	if Marked != nil {
		Marked(el, as)
	}
	return el
}

// Drawn, when set, gets each text as it is made, its words and the height of one
// line of it. The checks of the frames use it.
var Drawn func(el ui.Element, words func() string, line func() float32)

// line is a text that stays on one line and ends in dots.
func line[V ui.StringValue](v V, f appui.Font, c s.Color) ui.Element {
	return txt(v, f, c).Style(shortLine())
}

// pathLine is a path on one line. When it is too long it is cut in its middle, so
// that its start and its last folders show.
func pathLine[V ui.StringValue](v V, f appui.Font, c s.Color) ui.Element {
	return withMark(txt(v, f, c).Style(s.SingleLine(true), s.MaxLines(1)).TruncateMiddle(), MarkPath)
}

// mono is a text in the font of the terminal.
func mono[V ui.StringValue](v V, f appui.Font, c s.Color) ui.Element {
	el := ui.Text(v).Style(monoFace(f), s.TextColor(c))
	if Drawn != nil {
		size := textSize(f)
		Drawn(el, func() string { return wordsOf(v) }, func() float32 { return size() * f.Line / f.Size })
	}
	return el
}
