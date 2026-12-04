// Package mermaid is the tuios side of Mermaid diagrams: it finds the
// diagrams in a file, colours them from the tuios palette, and writes them as
// kitty graphics or as box-drawing text. The drawing itself is tuios.dev/sketch.
package mermaid

import (
	"bytes"
	"encoding/base64"
	"image/color"
	"io"
	"regexp"
	"strconv"
	"strings"

	sketch "tuios.dev/sketch/core"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

// Theme is the sketch theme of a tuios palette, for a diagram drawn on the
// pane's own background bg with its text colour fg. It maps the palette the
// way pele's launch video maps its palettes: lines in the text colour, quiet
// node fills a step off the background, the accent the blue of the theme and
// the eight series colours its ANSI hues, red, orange, yellow, green, cyan,
// blue, purple and pink. Every colour that carries text or a line is held to
// a contrast floor against bg: text at chromekit.ContrastFloor, lines, marks and
// series at chromekit.MarkFloor.
func Theme(pal chromekit.Palette, ansi [16]color.Color, bg, fg color.Color) *sketch.Theme {
	if bg == nil {
		bg = pal.Surface
	}
	if fg == nil {
		fg = pal.Fg
	}
	pick := func(i int, fallback color.Color) color.Color {
		if ansi[i] != nil {
			return ansi[i]
		}
		return fallback
	}
	red, green, yellow := pick(1, pal.Warn), pick(2, pal.Success), pick(3, pal.Warning)
	blue, magenta, cyan := pick(4, pal.Info), pick(5, pal.Accent), pick(6, pal.Info)
	accent := pal.Accent
	if accent == nil {
		accent = blue
	}
	surface := chromekit.MixColors(chromekit.MixColors(bg, fg, 0.07), accent, 0.04)
	surfaceAlt := chromekit.MixColors(bg, fg, 0.12)
	border := chromekit.MixColors(bg, fg, 0.22)
	text := readableOn(fg, chromekit.ContrastFloor, bg, surface, surfaceAlt)
	mark := func(c color.Color) color.Color { return chromekit.ReadableAt(c, bg, chromekit.MarkFloor) }
	t := &sketch.Theme{
		Bg:         bg,
		Fg:         text,
		Muted:      readableOn(chromekit.MixColors(fg, bg, 0.35), chromekit.ContrastFloor, bg, surfaceAlt),
		Line:       chromekit.ReadableAt(chromekit.MixColors(fg, bg, 0.1), bg, chromekit.ContrastFloor),
		Surface:    surface,
		SurfaceAlt: surfaceAlt,
		Border:     border,
		Accent:     mark(blue),
		Critical:   mark(red),
		Radius:     6,
	}
	t.FgOnLight, t.FgOnDark = onFills(bg, text)
	series := []color.Color{red, chromekit.MixColors(red, yellow, 0.5), yellow, green, cyan, blue, magenta, chromekit.MixColors(magenta, red, 0.4)}
	for i, c := range series {
		t.Series[i] = mark(c)
	}
	return t
}

var fillFlip = color.NRGBA{0x7e, 0x7e, 0x7e, 0xff}

const fillFloor = 4.0

func onFills(bg, fg color.Color) (onLight, onDark color.Color) {
	dark, light := bg, fg
	if chromekit.ContrastRatio(bg, color.Black) > chromekit.ContrastRatio(fg, color.Black) {
		dark, light = fg, bg
	}
	return toward(dark, color.Black), toward(light, color.White)
}

func toward(c, end color.Color) color.Color {
	for t := 0.0; t < 1; t += 0.05 {
		if k := chromekit.MixColors(c, end, t); chromekit.ContrastRatio(k, fillFlip) >= fillFloor {
			return k
		}
	}
	return end
}

func readableOn(c color.Color, floor float64, grounds ...color.Color) color.Color {
	least := func(c color.Color) float64 {
		m := 100.0
		for _, g := range grounds {
			m = min(m, chromekit.ContrastRatio(c, g))
		}
		return m
	}
	if least(c) >= floor {
		return c
	}
	best, bestT := color.Color(nil), 2.0
	for _, end := range []color.Color{color.White, color.Black} {
		for t := 0.05; t < bestT && t <= 1.0001; t += 0.05 {
			if k := chromekit.MixColors(c, end, t); least(k) >= floor {
				best, bestT = k, t
				break
			}
		}
	}
	if best != nil {
		return best
	}
	if least(color.White) > least(color.Black) {
		return color.White
	}
	return color.Black
}

// ThemeNames lists the names --theme and [mermaid] theme take.
func ThemeNames() []string {
	names := []string{"tuios"}
	for _, t := range sketch.Themes() {
		names = append(names, t.Name)
	}
	return names
}

// ThemeFor is the theme a name gives: "" or "tuios" builds one from the tuios
// palette, any other name is one of sketch's named themes.
func ThemeFor(name string, pal chromekit.Palette, ansi [16]color.Color, bg, fg color.Color) (*sketch.Theme, error) {
	if name == "" || strings.EqualFold(name, "tuios") {
		return Theme(pal, ansi, bg, fg), nil
	}
	if t, ok := sketch.ThemeNamed(name); ok {
		return t, nil
	}
	return nil, errfmt.Errorf("no theme named %q. Use one of: %s", name, strings.Join(ThemeNames(), ", "))
}

var reFence = regexp.MustCompile("(?ms)^[ \t]*(```+|~~~+)[ \t]*mermaid[^\n]*\n(.*?)^[ \t]*(```+|~~~+)[ \t]*$")

// Sources lists the diagrams in a file: each mermaid fence of a Markdown
// file, or the whole text of any other.
func Sources(name string, data []byte) []string {
	text := string(data)
	lower := strings.ToLower(name)
	if strings.HasSuffix(lower, ".md") || strings.HasSuffix(lower, ".markdown") || (name == "-" && strings.Contains(text, "```mermaid")) {
		var out []string
		for _, m := range reFence.FindAllStringSubmatch(text, -1) {
			out = append(out, m[2])
		}
		return out
	}
	if strings.TrimSpace(text) == "" {
		return nil
	}
	return []string{text}
}

// Kitty writes a PNG as a kitty graphics image in a box of cols by rows
// cells, and moves the cursor to the line under it.
//
// Both sides of the box are given. With the width alone the terminal works out
// the height from its own cell size, which is not the one the picture was
// sized for when the pane reports another (a tuios pane on a daemon that a
// client with another font set up): the picture then came out taller than the
// screen, its top scrolled away, and the next diagram was drawn into it. A
// fixed box takes exactly rows lines in every terminal.
func Kitty(w io.Writer, png []byte, cols, rows int) error {
	enc := base64.StdEncoding.EncodeToString(png)
	var b bytes.Buffer
	const chunk = 4096
	for i := 0; i < len(enc); i += chunk {
		end := min(i+chunk, len(enc))
		more := 0
		if end < len(enc) {
			more = 1
		}
		b.WriteString("\x1b_G")
		if i == 0 {
			b.WriteString("a=T,f=100,q=2,c=")
			b.WriteString(strconv.Itoa(cols))
			if rows > 0 {
				b.WriteString(",r=")
				b.WriteString(strconv.Itoa(rows))
			}
			b.WriteString(",")
		}
		b.WriteString("m=")
		b.WriteString(strconv.Itoa(more))
		b.WriteString(";")
		b.WriteString(enc[i:end])
		b.WriteString("\x1b\\")
	}
	b.WriteString("\r\n")
	_, err := w.Write(b.Bytes())
	return err
}
