package overlay

import (
	"image/color"
	"strings"
	"sync/atomic"

	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/kitlook"
	"github.com/charmbracelet/x/ansi"
	"tuios.dev/cellstr"
	"tuios.dev/ui"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/token"
)

var nerdFonts atomic.Bool

// SetNerdFonts records whether the font draws Nerd Font icons.
func SetNerdFonts(v bool) {
	nerdFonts.Store(v)
}

// UseNerdFonts reports whether the font draws Nerd Font icons.
func UseNerdFonts() bool {
	return nerdFonts.Load()
}

// Style returns a fresh lipgloss style already backgrounded with bg. Every
// fragment on a panel row must carry that row's background, otherwise a bare
// foreground style emits an ANSI reset that punches a transparent hole through
// the solid fill when the panel is composited over other content.
//
//go:noinline
func Style(bg color.Color) lipgloss.Style {
	return lipgloss.NewStyle().Background(bg)
}

// Chip renders a small inset pill (used for titles and tags).
//
// At 16 colours a chip on a slot is drawn in reverse video: the slot becomes
// the chip and the terminal's own background becomes its text, which reads in
// any palette where a fixed ink would only read in some.
func Chip(label string, bg, fg color.Color) string {
	if _, ok := bg.(ansi.BasicColor); ok && chromekit.CurrentDepth() == chromekit.Depth16 {
		return lipgloss.NewStyle().Foreground(bg).Reverse(true).Bold(true).Render(" " + label + " ")
	}
	return lipgloss.NewStyle().
		Background(bg).
		Foreground(fg).
		Bold(true).
		Padding(0, 1).
		Render(label)
}

// KeyBadge renders a single key combo as a subtle card-backed chip. The chip
// carries its own background so it reads on any row.
//
// The accent follows the terminal theme and the card does not, so the key is
// measured against the card before it is written on it. Unmeasured it read
// 2.45:1 with no theme at all, and this badge is what the splash, every panel
// footer and every dialog tell the user to press.
func KeyBadge(key string, pal chromekit.Palette) string {
	if !filled() {
		return Style(nil).Foreground(chromekit.Readable(pal.AccentBright, pal.Card)).Background(pal.Card).Bold(true).Render(" " + key + " ")
	}
	return kitlook.Inline(pal, pal.Panel, UseNerdFonts(), kit.KbdWidth(key), func(f *ui.Frame) { kit.Kbd(f, 0, 0, key) })
}

// KeyBadges joins several key badges with a bg-colored space.
func KeyBadges(keys []string, bg color.Color, pal chromekit.Palette) string {
	if len(keys) == 0 {
		return ""
	}
	badges := make([]string, 0, len(keys))
	for _, k := range keys {
		badges = append(badges, KeyBadge(k, pal))
	}
	return strings.Join(badges, Style(bg).Render(" "))
}

// Cycler renders an enum value as a ‹ value › control on the given row
// background. The returned left/right arrow widths are two cells each, which
// hosts use to hit-test decrement/increment clicks.
func Cycler(value string, selected bool, bg color.Color, pal chromekit.Palette) string {
	arrowColor := pal.FgMute
	valColor := pal.FgDim
	if selected {
		arrowColor = pal.AccentBright
		valColor = pal.Fg
	}
	left, right := chromekit.ArrowLeft(), chromekit.ArrowRight()
	arrow := Style(bg).Foreground(arrowColor)
	return arrow.Render(left+" ") +
		Style(bg).Foreground(valColor).Bold(selected).Render(value) +
		arrow.Render(" "+right)
}

// Toggle renders a boolean as an [ on ] / [ off ] control on the given row
// background.
func Toggle(on, selected bool, bg color.Color, pal chromekit.Palette) string {
	if filled() {
		if on {
			tint := chromekit.Shown(chromekit.MixColors(pal.Success, bg, 0.78))
			return Pill(" on ", tint, chromekit.Readable(pal.Success, tint), bg, selected)
		}
		return Pill(" off ", pal.Card, chromekit.ReadableAt(pal.FgDim, pal.Card, chromekit.ContrastFloor), bg, selected)
	}
	label := "off"
	fg := pal.FgMute
	if on {
		label = "on"
		fg = pal.Success
	}
	bracketColor := pal.FgMute
	if selected {
		bracketColor = pal.AccentBright
	}
	bracket := Style(bg).Foreground(bracketColor)
	return bracket.Render("[ ") +
		Style(bg).Foreground(fg).Bold(true).Render(label) +
		bracket.Render(" ]")
}

// Rule returns a full-width muted horizontal rule on the given background. It
// degrades like DashRule does: a panel's own separator was the last unguarded
// glyph the family drew in ASCII mode.
func Rule(width int, bg color.Color, pal chromekit.Palette) string {
	rule := chromekit.CurrentLook().Rule
	if width < 3 {
		rule = token.RuleDefault
	}
	switch rule {
	case token.RuleDashed:
		ink := chromekit.MixColors(bg, pal.Fg, 0.16)
		return Style(bg).Render(" ") + Style(bg).Foreground(ink).Render(strings.Repeat(chromekit.DashRuleGlyph(), max(width-2, 0))) + Style(bg).Render(" ")
	case token.RuleSolid:
		ink := chromekit.MixColors(bg, pal.Fg, 0.20)
		if chromekit.CurrentLook().Framed() {
			return Style(bg).Foreground(ink).Render(strings.Repeat(chromekit.RuleGlyph(), max(width, 0)))
		}
		return Style(bg).Render(" ") + Style(bg).Foreground(ink).Render(strings.Repeat(chromekit.RuleGlyph(), max(width-2, 0))) + Style(bg).Render(" ")
	case token.RuleBlank:
		return Style(bg).Render(strings.Repeat(" ", max(width, 0)))
	}
	if filled() {
		return Style(bg).Render(strings.Repeat(" ", max(width, 0)))
	}
	return Style(bg).Foreground(pal.FgMute).Render(strings.Repeat(chromekit.RuleGlyph(), max(width, 0)))
}

// Truncate shortens s to fit within maxWidth display cells, appending an
// ellipsis when it overflows.
func Truncate(s string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	ell := chromekit.Ellipsis()
	if cellstr.Width(ell) >= maxWidth {
		ell = ""
	}
	return cellstr.Cut(s, maxWidth, ell)
}
