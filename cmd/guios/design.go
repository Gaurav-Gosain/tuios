package main

import (
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"
)

const (
	fsCaption = 11
	fsSmall   = 12
	fsBody    = 13
	fsProse   = 14
	fsTitle   = 15
	fsDisplay = 20
	fsCode    = 12
)

const (
	wRegular  = 400
	wMedium   = 500
	wSemibold = 600
)

const (
	sp1 = 4
	sp2 = 8
	sp3 = 12
	sp4 = 16
	sp5 = 20
	sp6 = 24
	sp8 = 32
)

const (
	hControl   = 28
	hControlSm = 24
	hRow       = 32
	hRow2      = 48
	hChip      = 20
	hKbd       = 18
	dialogW    = 420
	paletteW   = 640
	measure    = 440
	threadW    = 760
	titleKeep  = 96
)

const (
	rChip    = 4
	rRow     = 6
	rControl = 8
	rPane    = 10
	rCard    = 14
	rSheet   = 18
)

var (
	tillyTileFill  = ui.Hex("#262637")
	tillyTileEdge  = ui.Hex("#45475a")
	tillyFocusEdge = ui.Hex("#74c7ec")
)

const (
	dHoverOut = 120 * time.Millisecond
	dPress    = 90 * time.Millisecond
	dFade     = 120 * time.Millisecond
	dArrive   = 180 * time.Millisecond
	dToggle   = 150 * time.Millisecond
)

func flat(s string) string {
	if strings.ContainsAny(s, "\n\r\t") {
		s = strings.Join(strings.Fields(s), " ")
	}
	return strings.TrimSuffix(strings.TrimSpace(s), "…")
}

func natural(c *ui.Context, s string, size float32, weight int) float32 {
	k := measureKey{s, size, weight}
	if w, ok := measured[k]; ok {
		return w
	}
	if len(measured) > 4096 {
		clear(measured)
	}
	w, _ := c.MeasureText(0, ui.Span{Text: s, Size: size, Weight: weight})
	measured[k] = w
	return w
}

type measureKey struct {
	s      string
	size   float32
	weight int
}

var measured = map[measureKey]float32{}

func oneLine(c *ui.Context, s string, size float32, weight int) ui.Element {
	s = flat(s)
	t := ui.Text(c, s).FontSize(size).SingleLine().Ellipsis("…").MinWidth(0).Shrink(1)
	if weight != 0 && weight != wRegular {
		t.FontWeight(weight)
	}
	if b := t.Bounds(); b.W > 0 && b.W+0.5 < natural(c, s, size, weight) {
		t.Tooltip(s)
	}
	return t
}

func startCut(c *ui.Context, s string, size float32, width float32) string {
	if width <= 0 || natural(c, s, size, 0) <= width {
		return s
	}
	k := cutKey{s, size, int(width)}
	if t, ok := cuts[k]; ok {
		return t
	}
	if len(cuts) > 1024 {
		clear(cuts)
	}
	r := []rune(s)
	t := ""
	for i := 1; i < len(r); i++ {
		if r[i] != '/' && r[i] != '\\' {
			continue
		}
		if tail := "…" + string(r[i:]); natural(c, tail, size, 0) <= width {
			t = tail
			break
		}
	}
	for i := 1; t == "" && i < len(r); i++ {
		if tail := "…" + string(r[i:]); natural(c, tail, size, 0) <= width {
			t = tail
		}
	}
	if t == "" {
		t = "…"
	}
	for i := 1; i < len(r); i++ {
		if tail := "…" + string(r[i:]); tail != t {
			delete(measured, measureKey{tail, size, 0})
		}
	}
	cuts[k] = t
	return t
}

func midCut(c *ui.Context, s string, size float32, weight int, width float32) string {
	if width <= 0 || natural(c, s, size, weight) <= width {
		return s
	}
	k := cutKey{s + "\x00mid", size + float32(weight)/10000, int(width)}
	if t, ok := cuts[k]; ok {
		return t
	}
	if len(cuts) > 1024 {
		clear(cuts)
	}
	r := []rune(s)
	t := "…"
	for n := len(r) - 1; n >= 2; n-- {
		head := n / 2
		cand := string(r[:head]) + "…" + string(r[len(r)-(n-head):])
		fits := natural(c, cand, size, weight) <= width
		delete(measured, measureKey{cand, size, weight})
		if fits {
			t = cand
			break
		}
	}
	cuts[k] = t
	return t
}

type cutKey struct {
	s     string
	size  float32
	width int
}

var cuts = map[cutKey]string{}

func keyHint(c *ui.Context, pal *palette, key, what string) {
	ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
		kbd(c, pal, key)
		ui.Text(c, what).FontSize(fsSmall).TextColor(pal.textMuted).SingleLine()
	})
}

func countBadge(c *ui.Context, n int, bg, fg ui.Color) {
	ui.Row(c).Height(hKbd).MinWidth(hKbd).Padding(0, 6).Radius(hKbd / 2).Background(bg).AlignItems(ui.Center).Justify(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, itoa(n)).FontSize(fsCaption).FontWeight(wSemibold).FontFeatures("tnum").TextColor(fg).SingleLine()
	})
}

func pathLine(c *ui.Context, key, path string, size float32, col ui.Color) ui.Element {
	box := ui.Box(c.Key(key)).Grow(1).MinWidth(0)
	w := box.Bounds().W
	box.Children(func() {
		s := startCut(c, path, size, w)
		t := ui.Text(c, s).FontSize(size).TextColor(col).SingleLine()
		if s != path {
			t.Tooltip(path)
		}
	})
	return box
}

func emptyBlock(c *ui.Context, pal *palette, icon *ui.SVG, title, detail string, display bool, actions func()) {
	ui.Column(c).Fill().Center().Gap(0).Padding(sp6).Children(func() {
		if icon != nil {
			ui.Box(c).Size(40, 40).Radius(rCard).Center().Background(pal.chip).TextColor(pal.textFaint).Margin(0, 0, sp4, 0).Children(func() {
				ui.Icon(c, icon).Size(20, 20)
			})
		}
		size := float32(fsTitle)
		if display {
			size = fsDisplay
		}
		ui.Text(c, title).FontSize(size).FontWeight(wSemibold).TextColor(pal.text).TextAlign(ui.Center).MaxWidth(measure).MaxLines(2)
		if detail != "" {
			body := ui.Text(c, detail).FontSize(fsBody).TextColor(pal.textMuted).MaxWidth(measure).TextAlign(ui.Center).LineHeight(1.45).Margin(sp2, 0, 0, 0)
			if !display {
				body.MaxLines(3)
			}
		}
		if actions != nil {
			ui.Row(c).Gap(sp2).Margin(sp5, 0, 0, 0).Wrap().Justify(ui.Center).Children(actions)
		}
	})
}
