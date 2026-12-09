package main

import (
	"math"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

var (
	lucideTerminal = glyph("lucide-square-terminal")
	lucideServer   = glyph("lucide-server")
	lucideSettings = glyph("lucide-settings")
	lucidePanel    = glyph("lucide-panel-left")
	lucidePlus     = glyph("lucide-plus")
	lucideClip     = glyph("lucide-paperclip")
	lucideArrowUp  = glyph("lucide-arrow-up")
	lucideSearch   = glyph("lucide-search")
	lucideFolder   = glyph("lucide-folder")
	lucideSplit    = glyph("lucide-columns-2")
	lucideZoom     = glyph("lucide-maximize-2")
	lucideClose    = glyph("lucide-x")
	tillyFace      = glyph("tilly-face")
)

type brand struct {
	bg, fg ui.Color
	scale  float32
	ring   bool
}

var brands = map[string]brand{
	"claude": {ui.Hex("#d97757"), ui.Hex("#ffffff"), 0.66, false},
	"codex":  {ui.Hex("#ffffff"), ui.Hex("#0c0c0e"), 0.62, true},
	"gemini": {ui.Hex("#1d2433"), ui.Hex("#8ab4ff"), 0.62, false},
}

var plainBrand = brand{ui.Hex("#2a2a2e"), ui.Hex("#e6e6e9"), 0.6, false}

func brandTile(c *ui.Context, harness string, size float32) ui.Element {
	name := harnessName(harness)
	b, ok := brands[name]
	svg := programIcons[name]
	if !ok {
		b = plainBrand
	}
	if svg == nil {
		svg = lucideTerminal
	}
	g := float32(math.Round(float64(size * b.scale)))
	tile := ui.Row(c).Size(size, size).Shrink(0).Radius(float32(math.Round(float64(size * 0.27)))).Background(b.bg).
		Justify(ui.Center).AlignItems(ui.Center)
	if b.ring {
		tile.InsetShadow(0, 0, 0, 1, ui.RGBA(0, 0, 0, 0.10))
	}
	tile.Children(func() { ui.Icon(c, svg).Size(g, g).TextColor(b.fg) })
	return tile
}

func wellColor(pal *palette) ui.Color {
	if pal.dark {
		return ui.RGBA(255, 255, 255, 0.045)
	}
	return ui.RGBA(0, 0, 0, 0.035)
}

func smallDot(c *ui.Context, pal *palette, st proto.Status, size float32) {
	switch st {
	case proto.Waiting:
		needDot(c, pal, size).Label(locales.StatusNeedsYou())
	case proto.Failed:
		ui.Box(c).Size(size, size).Radius(size / 2).Background(pal.danger).Shrink(0).Label(locales.StatusFailed())
	}
}

func (a *App) localAgents() int {
	if !a.ck.loaded {
		return 0
	}
	return len(a.ck.agents)
}

func (a *App) machinesUp() int {
	n := 0
	for _, h := range a.hosts {
		if h.conn == connReady {
			n++
		}
	}
	return n
}

func paneControlsW(multi bool) float32 {
	if multi {
		return 3 * hControl
	}
	return hControl
}
