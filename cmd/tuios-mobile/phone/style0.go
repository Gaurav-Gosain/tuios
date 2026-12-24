//go:build mygo0

package phone

import (
	"image/color"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

// Font families the app registers (RegisterFonts).
const (
	UIFont   = "tuios UI"
	MonoFont = "tuios Mono"
)

// Style is the look of one appearance: the tokens of design v2 as MyGo
// colours, and the phone type scale.
type Style struct {
	Dark bool
	Grey bool
	T    appui.Tokens

	Ground, Pane, Raised, Sheet, Well ui.Color
	Text, Text2, Text3                ui.Color
	Line, Line2, Fill, Fill2, Sel     ui.Color
	PrimBg, PrimFg, Accent            ui.Color
	Need, Work, Err, Ok, Scrim        ui.Color

	Type appui.TypeScale
}

// NewStyle is the style of the set of colours that a person picked.
func NewStyle(grey, dark bool) *Style {
	t := appui.PhoneTokens(grey, dark)
	return &Style{
		Dark: dark, Grey: grey, T: t,
		Ground: col(t.Ground), Pane: col(t.Pane), Raised: col(t.Raised), Sheet: col(t.Sheet), Well: col(t.Well),
		Text: col(t.Text), Text2: col(t.Text2), Text3: col(t.Text3),
		Line: col(t.Line), Line2: col(t.Line2), Fill: col(t.Fill), Fill2: col(t.Fill2), Sel: col(t.Sel),
		PrimBg: col(t.PrimBg), PrimFg: col(t.PrimFg), Accent: col(t.Accent),
		Need: col(t.Need), Work: col(t.Work), Err: col(t.Err), Ok: col(t.Ok), Scrim: col(t.Scrim),
		Type: appui.PhoneType,
	}
}

func col(c color.Color) ui.Color {
	n := color.NRGBAModel.Convert(c).(color.NRGBA)
	return ui.Color{R: n.R, G: n.G, B: n.B, A: n.A}
}

// Theme is the MyGo theme for the controls the app takes from MyGo, such
// as text inputs.
func (s *Style) Theme() *ui.Theme {
	t := ui.LightTheme()
	if s.Dark {
		t = ui.DarkTheme()
	}
	t.Background, t.Surface, t.Text, t.TextMuted = s.Ground, s.Raised, s.Text, s.Text3
	t.Border, t.Accent, t.AccentText = s.Line2, s.Accent, s.PrimFg
	t.Warning, t.Success = s.Need, s.Ok
	t.Font = UIFont
	return t
}

// Text is s in a role of the type scale.
func (s *Style) Txt(c *ui.Context, str string, f appui.Font, clr ui.Color) ui.Element {
	return ui.Text(c, str).Font(UIFont).FontSize(f.Size).FixedLineHeight(f.Line).FontWeight(f.Weight).
		FontFeatures("cv11", "ss01").TextColor(clr)
}

// Mono is s in the mono font.
func (s *Style) Mono(c *ui.Context, str string, f appui.Font, clr ui.Color) ui.Element {
	return ui.Text(c, str).Font(MonoFont).FontSize(f.Size).FixedLineHeight(f.Line).FontWeight(f.Weight).TextColor(clr)
}

var (
	fontNav     = appui.Font{Size: 15, Line: 20, Weight: 500}
	fontSmall   = appui.Font{Size: 13, Line: 18, Weight: 400}
	fontMenu    = appui.Font{Size: 16, Line: 21, Weight: 400}
	fontKey     = appui.Font{Size: 16, Line: 20, Weight: 400}
	fontSheetT  = appui.Font{Size: 24, Line: 30, Weight: 600}
	fontAskT    = appui.Font{Size: 20, Line: 26, Weight: 600}
	fontCardT   = appui.Font{Size: 22, Line: 28, Weight: 600}
	fontEmpty   = appui.Font{Size: 30, Line: 36, Weight: 400}
	fontHint    = appui.Font{Size: 17, Line: 24, Weight: 400}
	fontHeader  = appui.Font{Size: 17, Line: 22, Weight: 500}
	fontSubhead = appui.Font{Size: 14, Line: 19, Weight: 400}
)
