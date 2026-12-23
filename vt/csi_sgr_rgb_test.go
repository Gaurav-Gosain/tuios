package vt

import (
	"image/color"
	"math/rand/v2"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/parser"
)

func randomSgrParams(rng *rand.Rand) ansi.Params {
	values := []int{38, 48, 58, 2, 2, 2, 5, 0, 1, 4, 7, 255, 256, 300, 17, parser.MissingParam}
	params := make(ansi.Params, 1+rng.IntN(10))
	for i := range params {
		v := values[rng.IntN(len(values))]
		if rng.IntN(3) == 0 {
			v = rng.IntN(1000)
		}
		if rng.IntN(2) == 0 {
			v |= parser.HasMoreFlag
		}
		params[i] = ansi.Param(v)
	}
	return params
}

// TestRGBParamsMatchReadStyleColor holds the truecolor shortcut to
// ansi.ReadStyleColor: wherever rgbParams accepts a list, ReadStyleColor reads
// it as five parameters and the same colour.
func TestRGBParamsMatchReadStyleColor(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 5))
	e := NewEmulator(4, 2)
	accepted := 0
	for range 200000 {
		params := randomSgrParams(rng)
		r, g, b, ok := rgbParams(params)
		if !ok {
			continue
		}
		accepted++
		var want color.Color
		if n := ansi.ReadStyleColor(params, &want); n != 5 {
			t.Fatalf("%v: rgbParams accepts it, ReadStyleColor reads %d parameters", params, n)
		}
		if got := e.rgbColor(r, g, b); got != want {
			t.Fatalf("%v: shortcut gives %#v, ReadStyleColor %#v", params, got, want)
		}
	}
	if accepted < 100 {
		t.Fatalf("only %d random lists took the shortcut; the test is not exercising it", accepted)
	}
}

func sgrReadStyleDiffers(params ansi.Params) bool {
	for _, p := range params {
		if p.Param(0) == 21 || (p.Param(0) == 4 && p.HasMore()) {
			return true
		}
	}
	return false
}

// TestHandleSgrMatchesReadStyle drives the unthemed SGR path, which takes a
// shortcut for a lone truecolor colour, with random parameter lists and
// compares the pen with what uv.ReadStyle makes of the same list.
//
// handleSgr used to hand the unthemed case to uv.ReadStyle, so this test held
// the two equal on every list. It now sends every SGR through
// readStyleWithTheme, which differs from uv.ReadStyle on purpose in the two
// places sgrReadStyleDiffers names, so a list with either is held to
// readStyleWithTheme instead. Every other list must still agree with
// uv.ReadStyle, which is what shows the change of reader moved nothing else.
func TestHandleSgrMatchesReadStyle(t *testing.T) {
	rng := rand.New(rand.NewPCG(9, 4))
	e := NewEmulator(4, 2)
	if e.hasThemeColors() {
		t.Skip("a fresh emulator has theme colours")
	}
	for range 100000 {
		start := uv.Style{Fg: ansi.BasicColor(3), Bg: ansi.RGBColor{R: 0x10, G: 0x20, B: 0x30}, Attrs: uint8(rng.IntN(256))}
		params := randomSgrParams(rng)
		if rng.IntN(2) == 0 {
			params = ansi.Params{ansi.Param([]int{38, 48, 58}[rng.IntN(3)]), 2,
				ansi.Param(rng.IntN(300)), ansi.Param(rng.IntN(300)), ansi.Param(rng.IntN(300))}
			if rng.IntN(2) == 0 {
				for i := range 4 {
					params[i] |= parser.HasMoreFlag
				}
			}
		}
		want := start
		reader := "uv.ReadStyle"
		if sgrReadStyleDiffers(params) {
			reader = "readStyleWithTheme"
			cur := Cursor{Pen: want}
			e.readStyleWithTheme(params, &cur)
			want = cur.Pen
		} else {
			uv.ReadStyle(params, &want)
		}
		e.scr.cur.Pen = start
		e.handleSgr(params)
		if got := e.scr.cur.Pen; !got.Equal(&want) {
			t.Fatalf("%v: pen %#v, %s %#v", params, got, reader, want)
		}
	}
}
