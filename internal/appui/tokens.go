package appui

import (
	"image/color"

	colorful "github.com/lucasb-eyer/go-colorful"
)

// Tokens are the colours of the app chrome (design v2). Chrome is neutral
// grey: a theme reaches it only as a faint hue (Tinted). The state colours
// do not change with the theme, and the terminal palette is the theme's.
type Tokens struct {
	Dark bool

	Ground, Pane, Raised, Sheet, Well color.Color
	Text, Text2, Text3                color.Color
	Line, Line2, Fill, Fill2, Sel     color.Color
	PrimBg, PrimFg, Accent            color.Color
	Need, Work, Err, Ok               color.Color
	Scrim                             color.Color
}

func rgb(v uint32) color.NRGBA {
	return color.NRGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 0xff}
}

func white(pct float64) color.NRGBA { return color.NRGBA{0xff, 0xff, 0xff, alpha(pct)} }
func black(pct float64) color.NRGBA { return color.NRGBA{0, 0, 0, alpha(pct)} }
func alpha(pct float64) uint8       { return uint8(pct*255/100 + 0.5) }

// Dark is the dark set.
var Dark = Tokens{
	Dark:   true,
	Ground: rgb(0x0c0c0e), Pane: rgb(0x121214), Raised: rgb(0x1a1a1d), Sheet: rgb(0x161618), Well: white(4.5),
	Text: rgb(0xededef), Text2: rgb(0xa1a1a8), Text3: rgb(0x7c7c83),
	Line: white(7), Line2: white(12), Fill: white(6), Fill2: white(10), Sel: white(7.5),
	PrimBg: rgb(0xf2f2f3), PrimFg: rgb(0x0c0c0e), Accent: rgb(0x5b8cff),
	Need: rgb(0xf0a33a), Work: rgb(0x6aa6ff), Err: rgb(0xff6b61), Ok: rgb(0x4cc38a),
	Scrim: black(55),
}

// Light is the light set. Its selected row is white with a small shadow.
var Light = Tokens{
	Ground: rgb(0xf7f7f8), Pane: rgb(0xffffff), Raised: rgb(0xffffff), Sheet: rgb(0xffffff), Well: black(3.5),
	Text: rgb(0x111113), Text2: rgb(0x5d5e66), Text3: rgb(0x75767d),
	Line: black(7.5), Line2: black(12), Fill: black(5), Fill2: black(8), Sel: rgb(0xffffff),
	PrimBg: rgb(0x111113), PrimFg: rgb(0xffffff), Accent: rgb(0x2f6bff),
	Need: rgb(0xb45f06), Work: rgb(0x2563eb), Err: rgb(0xd33a2f), Ok: rgb(0x16884f),
	Scrim: color.NRGBA{20, 20, 24, alpha(28)},
}

// MaxChromeChroma is the most oklch chroma a theme gives the chrome.
const MaxChromeChroma = 0.01

// ForGround is the set for a theme's background: Dark or Light by its
// lightness, tinted by its hue.
func ForGround(bg color.Color) Tokens {
	if bg == nil {
		return Dark
	}
	c, ok := colorful.MakeColor(bg)
	if !ok {
		return Dark
	}
	if l, _, _ := c.OkLch(); l > 0.6 {
		return Light.Tinted(bg)
	}
	return Dark.Tinted(bg)
}

// Tinted gives the opaque grey tokens the hue of bg at a chroma of at most
// MaxChromeChroma, so a blue theme gives a faintly cool grey. Translucent
// tokens, the accent and the state colours stay as they are.
func (t Tokens) Tinted(bg color.Color) Tokens {
	if bg == nil {
		return t
	}
	c, ok := colorful.MakeColor(bg)
	if !ok {
		return t
	}
	_, chroma, hue := c.OkLch()
	chroma = min(chroma, MaxChromeChroma)
	for _, p := range []*color.Color{&t.Ground, &t.Pane, &t.Raised, &t.Sheet, &t.Text, &t.Text2, &t.Text3, &t.PrimBg, &t.PrimFg} {
		*p = tint(*p, chroma, hue)
	}
	if !t.Dark {
		t.Sel = tint(t.Sel, chroma, hue)
	}
	return t
}

func tint(c color.Color, chroma, hue float64) color.Color {
	cf, ok := colorful.MakeColor(c)
	if !ok {
		return c
	}
	l, _, _ := cf.OkLch()
	r, g, b := colorful.OkLch(l, chroma, hue).Clamped().RGB255()
	return color.NRGBA{r, g, b, 0xff}
}

// Font is one role of the type scale: size and line height in points, and
// the weight.
type Font struct {
	Size, Line float32
	Weight     int
}

// TypeScale is the type of one form factor.
type TypeScale struct {
	Title, Decision, RowName, RowLine, Meta, Section, Button, KeyHint, Command, Terminal Font
}

// PhoneType and DesktopType are the scales of design v2. The phone has no
// key hints and the desktop no screen title.
var (
	PhoneType = TypeScale{
		Title: Font{30, 36, 600}, Decision: Font{28, 34, 600}, RowName: Font{16, 21, 500}, RowLine: Font{15, 20, 400},
		Meta: Font{13, 18, 400}, Section: Font{13, 18, 500}, Button: Font{16, 21, 500},
		Command: Font{14, 21, 400}, Terminal: Font{13, 18, 400},
	}
	DesktopType = TypeScale{
		Decision: Font{16, 22, 600}, RowName: Font{13, 17, 500}, RowLine: Font{12.5, 17, 400},
		Meta: Font{12, 16, 400}, Section: Font{13, 18, 500}, Button: Font{13, 17, 500}, KeyHint: Font{11, 14, 500},
		Command: Font{12, 19, 400}, Terminal: Font{12.5, 19, 400},
	}
)

// Spacing and sizes of design v2, in dp on the phone and points on the
// desktop. The base unit is 4.
const (
	Unit           = 4
	PhoneMargin    = 20
	PhoneTile      = 28
	SidebarWidth   = 268
	SidebarRow     = 44
	SidebarTile    = 20
	StageGap       = 8
	RailWidth      = 76
	ListWidth      = 332
	MediumList     = 320
	PopoverWidth   = 360
	PopoverRow     = 40
	KeyBarHeight   = 52
	KeyHeight      = 38
	KeyRadius      = 10
	CardRadius     = 24
	FloatRadius    = 22
	SheetRadius    = 34
	PaneRadius     = 12
	PopoverRadius  = 14
	PhoneSelRadius = 16
	SelRadius      = 8
)

// TileRadius is the corner of an agent tile of size s.
func TileRadius(s float32) float32 { return s * 0.27 }

// StateDot is the size of the state dot on an agent tile of size s.
func StateDot(s float32) float32 { return max(7, s*0.34) }
