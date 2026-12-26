// Package kitlook draws tuios.dev/ui kit parts in the tuios look. It builds
// a kit theme from the chrome palette, so a kit part keeps the colours each
// tuios theme was crafted with, and it copies a kit frame into the cells the
// compositor draws.
package kitlook

import (
	"image/color"
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"tuios.dev/ui/token"
)

var memo struct {
	sync.Mutex
	pal chromekit.Palette
	fit *token.Fitted
}

// Theme returns the kit theme for p, fitted to the depth p was built for. It
// keeps the last result, so a caller can ask for it every frame.
func Theme(p *chromekit.Palette) *token.Fitted {
	memo.Lock()
	defer memo.Unlock()
	if memo.fit != nil && memo.pal == *p {
		return memo.fit
	}
	memo.pal, memo.fit = *p, build(p)
	return memo.fit
}

func build(p *chromekit.Palette) *token.Fitted {
	var r token.Ramps
	r.Grounds[token.Canvas] = p.Canvas
	r.Grounds[token.Sunken] = p.Canvas
	r.Grounds[token.Surface] = p.Surface
	r.Grounds[token.Raised] = p.Panel
	r.Grounds[token.Overlay] = p.Surface
	r.Ink, r.Muted, r.Faint = p.Fg, p.FgDim, p.FgMute
	r.Accent = p.Accent
	r.Success, r.Warning, r.Danger, r.Info = p.Success, p.Warning, p.Warn, p.Info
	r.Selected, r.Focused, r.Hover = p.RowSelQuiet, p.RowSel, p.Hover
	if p.Depth == chromekit.Depth16 {
		r.Grounds = [len(r.Grounds)]color.Color{}
		r.Ink, r.Muted, r.Selected, r.Focused, r.Hover = nil, nil, nil, nil, nil
	}
	t, err := token.FromRamps(r)
	if err != nil {
		r.Accent = color.RGBA{0x7a, 0xa2, 0xf7, 0xff}
		t, _ = token.FromRamps(r)
	}
	return t.Fit(depthOf(p.Depth))
}

func depthOf(d chromekit.Depth) token.Depth {
	switch d {
	case chromekit.Depth256:
		return token.Color256
	case chromekit.Depth16:
		return token.Color16
	}
	return token.TrueColor
}
