package overlay

import (
	"image/color"
	"strings"
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/kitlook"
	"github.com/charmbracelet/x/ansi"
	"tuios.dev/ui"
)

// PillCaps holds the two round cap glyphs a pill is drawn with.
const PillCaps = pillCapLeft + pillCapRight

const (
	pillCapLeft  = "\ue0b6"
	pillCapRight = "\ue0b4"
)

func filled() bool { return chromekit.CurrentDepth() != chromekit.Depth16 }

// Pill draws label on fill with round caps, on ground. It is two cells wider
// than label. Without Nerd Fonts the caps are plain cells of fill. At 16
// colours the pill is reverse video in fill's slot.
func Pill(label string, fill, fg, ground color.Color, bold bool) string {
	if !filled() {
		if _, ok := fill.(ansi.BasicColor); ok {
			return Style(nil).Foreground(fill).Reverse(true).Bold(bold).Render(" " + label + " ")
		}
		return Style(nil).Foreground(fg).Bold(bold).Render(" " + label + " ")
	}
	body := Style(fill).Foreground(fg).Bold(bold)
	if !UseNerdFonts() || chromekit.UseASCII() {
		return body.Render(" " + label + " ")
	}
	edge := Style(ground).Foreground(fill)
	return edge.Render(pillCapLeft) + body.Render(label) + edge.Render(pillCapRight)
}

// DialogGround is the fill a Dialog draws its body on. A dialog body drawn on
// it needs no restyling.
func DialogGround(pal chromekit.Palette) color.Color {
	if !raised(pal) {
		return pal.Canvas
	}
	return pal.Surface
}

// Raised reports whether a dialog draws as a raised surface with its hints on
// a band, rather than in a frame.
func Raised(pal chromekit.Palette) bool { return raised(pal) }

func raised(pal chromekit.Palette) bool {
	return filled() && !pal.Framed && pal.Frame == nil
}

// Button draws a button label as a pill. A primary button is the one Enter
// presses: accent fill. Any other button sits on Card.
func Button(label string, primary bool, ground color.Color, pal chromekit.Palette) string {
	if primary {
		return Pill(label, pal.Accent, pal.PillFg, ground, true)
	}
	return Pill(label, pal.Card, chromekit.Readable(pal.Fg, pal.Card), ground, false)
}

// Badge draws label as a kit badge in tone on ground: the tone as ink on
// the tone carried most of the way into ground. At 16 colours it is the
// tone as text.
func Badge(label string, tone ui.Tone, ground color.Color, pal chromekit.Palette) string {
	if !filled() {
		t := kitlook.Slot(pal, "text.tone", tone, ground)
		return Style(ground).Foreground(t.Fg).Render(" " + label + " ")
	}
	b := kitlook.Slot(pal, "badge", tone, ground)
	return Pill(label, b.Bg, b.Fg, ground, b.Bold)
}

// Reground returns s with every span on from's ground moved to to's ground.
// It rewrites the colour in the escape codes and leaves the text alone, so a
// line styled for the canvas lands on a dialog's raised ground for the cost
// of a search.
func Reground(s string, from, to color.Color) string {
	f, t := bgParam(from), bgParam(to)
	if f == "" || f == t {
		return s
	}
	return strings.ReplaceAll(s, f, t)
}

var bgMemo struct {
	sync.Mutex
	m map[color.Color]string
}

func bgParam(c color.Color) string {
	if c == nil || chromekit.IsNoColor(c) {
		return ""
	}
	bgMemo.Lock()
	defer bgMemo.Unlock()
	if p, ok := bgMemo.m[c]; ok {
		return p
	}
	s := Style(c).Render(" ")
	p := ""
	if i := strings.Index(s, "\x1b["); i >= 0 {
		if j := strings.IndexByte(s[i:], 'm'); j > 2 {
			p = s[i+2 : i+j]
		}
	}
	if bgMemo.m == nil || len(bgMemo.m) >= 64 {
		bgMemo.m = make(map[color.Color]string, 64)
	}
	bgMemo.m[c] = p
	return p
}
