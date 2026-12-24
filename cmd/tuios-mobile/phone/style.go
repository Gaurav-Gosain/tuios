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
// of the window by itself, so no view reads the theme.
var tone = struct {
	Ground, Pane, Raised, Sheet, Well s.Color
	Text, Text2, Text3                s.Color
	Line, Line2, Fill, Fill2, Sel     s.Color
	PrimBg, PrimFg, Accent            s.Color
	Need, Work, Err, Ok, Scrim        s.Color
	Shadow, White                     s.Color
}{
	Ground: both(appui.Light.Ground, appui.Dark.Ground), Pane: both(appui.Light.Pane, appui.Dark.Pane),
	Raised: both(appui.Light.Raised, appui.Dark.Raised), Sheet: both(appui.Light.Sheet, appui.Dark.Sheet),
	Well: both(appui.Light.Well, appui.Dark.Well),
	Text: both(appui.Light.Text, appui.Dark.Text), Text2: both(appui.Light.Text2, appui.Dark.Text2), Text3: both(appui.Light.Text3, appui.Dark.Text3),
	Line: both(appui.Light.Line, appui.Dark.Line), Line2: both(appui.Light.Line2, appui.Dark.Line2),
	Fill: both(appui.Light.Fill, appui.Dark.Fill), Fill2: both(appui.Light.Fill2, appui.Dark.Fill2), Sel: both(appui.Light.Sel, appui.Dark.Sel),
	PrimBg: both(appui.Light.PrimBg, appui.Dark.PrimBg), PrimFg: both(appui.Light.PrimFg, appui.Dark.PrimFg), Accent: both(appui.Light.Accent, appui.Dark.Accent),
	Need: both(appui.Light.Need, appui.Dark.Need), Work: both(appui.Light.Work, appui.Dark.Work), Err: both(appui.Light.Err, appui.Dark.Err),
	Ok: both(appui.Light.Ok, appui.Dark.Ok), Scrim: both(appui.Light.Scrim, appui.Dark.Scrim),
	Shadow: s.LightDark(s.RGBA(0, 0, 0, 0.14), s.RGBA(0, 0, 0, 0.7)), White: s.RGB(255, 255, 255),
}

func both(light, dark color.Color) s.Color { return s.LightDark(col(light), col(dark)) }

func col(c color.Color) s.Color {
	n := color.NRGBAModel.Convert(c).(color.NRGBA)
	return s.RGBA(n.R, n.G, n.B, float32(n.A)/255)
}

// themeOf is the MyGo theme for the controls that the app takes from MyGo.
func themeOf(dark bool) *ui.Theme {
	t, k := ui.LightTheme(), appui.Light
	if dark {
		t, k = ui.DarkTheme(), appui.Dark
	}
	t.Background, t.Surface, t.Text, t.TextMuted = col(k.Ground), col(k.Raised), col(k.Text), col(k.Text3)
	t.Border, t.Accent, t.AccentText = col(k.Line2), col(k.Accent), col(k.PrimFg)
	t.Danger, t.Warning, t.Success = col(k.Err), col(k.Need), col(k.Ok)
	t.Font, t.FontSize = UIFont, font.Body.Size
	return t
}

// font is the type of the app: names, buttons, fields and the text of an
// agent are Body, the line under a name is Line, and nothing is under Tab.
var font = struct {
	Title, Card, Sheet, Empty, Name, Body, Button, Line, Section, Small, Tab, Header, Command appui.Font
}{
	Title: appui.PhoneType.Title, Card: appui.Font{Size: 22, Line: 28, Weight: 600}, Sheet: appui.Font{Size: 20, Line: 26, Weight: 600},
	Empty: appui.Font{Size: 30, Line: 36, Weight: 400}, Name: appui.PhoneType.RowName, Body: appui.Font{Size: 17, Line: 24, Weight: 400},
	Button: appui.PhoneType.Button, Line: appui.PhoneType.RowLine, Section: appui.PhoneType.Section, Small: appui.PhoneType.Meta,
	Tab: appui.Font{Size: 11, Line: 14, Weight: 500}, Header: appui.Font{Size: 17, Line: 22, Weight: 500}, Command: appui.PhoneType.Command,
}

// touch is the least size of what a finger touches.
const touch = 44

const (
	leastScale = 0.85
	mostScale  = 2
	// largeText is the text size from which a name takes two lines in place
	// of dots.
	largeText = 1.25
	// hugeText is the text size from which what stands side by side goes
	// under each other.
	hugeText = 1.5
)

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
	return s.Of(s.SingleLine(func() bool { return !large() }), s.MaxLines(func() int {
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
	return ui.Text(v).Style(face(f), s.TextColor(c))
}

// line is a text that stays on one line and ends in dots.
func line[V ui.StringValue](v V, f appui.Font, c s.Color) ui.Element {
	return txt(v, f, c).Style(shortLine())
}

// mono is a text in the font of the terminal.
func mono[V ui.StringValue](v V, f appui.Font, c s.Color) ui.Element {
	return ui.Text(v).Style(monoFace(f), s.TextColor(c))
}
