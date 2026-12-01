package main

import (
	_ "embed"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

//go:embed brand/tilly.svg
var tillyFullSVG []byte

//go:embed brand/tilly-body.svg
var tillyBodySVG []byte

var (
	tillyFull = ui.MustParseSVG(tillyFullSVG)
	tillyBody = ui.MustParseSVG(tillyBodySVG)
)

const (
	tillyUnit  = 3.5 / 512
	tillyAreaX = (46 + 3.5*30) / 512
	tillyAreaY = (32 + 3.5*48) / 512
	tillyAreaW = 3.5 * 60 / 512
	tillyAreaH = 3.5 * 44 / 512
	tillyStep  = 250 * time.Millisecond
)

type tillyState struct {
	seen    bool
	waiting map[string]bool
	blinkAt time.Time
	blinkID string
}

type tillyTile struct {
	r      frac
	focus  bool
	needs  bool
	paneID string
}

func (a *App) tilly(c *ui.Context, pal *palette, key string, size float32, s *proto.Session) ui.Element {
	box := ui.Box(c.Key(key)).Size(size, size).Shrink(0)
	if s == nil {
		box.Children(func() { ui.Image(c, tillyFull).Size(size, size) })
		return box
	}
	tiles := tillyTiles(s)
	now := c.Now()
	a.tillyNotice(c, tiles, now)
	blinkID, since := a.tillyS.blinkID, now.Sub(a.tillyS.blinkAt)
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		p.Image(tillyBody, r, ui.Contain)
		u := r.W * tillyUnit
		area := ui.Rect{X: r.X + r.W*tillyAreaX, Y: r.Y + r.H*tillyAreaY, W: r.W * tillyAreaW, H: r.H * tillyAreaH}
		gap := max(3*u, 1)
		radius := max(4*u, 1)
		line := max(1.6*u, 0.75)
		for _, t := range tiles {
			tr := ui.Rect{X: area.X + float32(t.r.x)*(area.W+gap), Y: area.Y + float32(t.r.y)*(area.H+gap),
				W: float32(t.r.w)*(area.W+gap) - gap, H: float32(t.r.h)*(area.H+gap) - gap}
			if tr.W <= 0 || tr.H <= 0 {
				continue
			}
			lit := t.needs
			if t.needs && t.paneID == blinkID && since < 3*tillyStep {
				lit = int(since/tillyStep)%2 == 1
				p.After(tillyStep - since%tillyStep)
			}
			switch {
			case lit:
				p.Fill(tr, pal.attention, radius)
			default:
				p.Fill(tr, tillyTileFill, radius)
				edge, w := tillyTileEdge, line
				if t.focus {
					edge, w = tillyFocusEdge, line*1.25
				}
				p.Stroke(tr, edge, radius, w)
			}
		}
	})
	box.Label(s.Name)
	return box
}

func (a *App) tillyNotice(c *ui.Context, tiles []tillyTile, now time.Time) {
	st := &a.tillyS
	waiting := map[string]bool{}
	for _, t := range tiles {
		if t.needs {
			waiting[t.paneID] = true
			if st.seen && !st.waiting[t.paneID] && !c.Preferences().ReduceMotion && !c.Instant() {
				st.blinkAt, st.blinkID = now, t.paneID
			}
		}
	}
	st.seen, st.waiting = true, waiting
}

func tillyTiles(s *proto.Session) []tillyTile {
	byID := map[string]*proto.Pane{}
	for i := range s.Panes {
		byID[s.Panes[i].ID] = &s.Panes[i]
	}
	rects := map[string]frac{}
	switch {
	case s.Zoomed != "" && byID[s.Zoomed] != nil:
		rects[s.Zoomed] = frac{0, 0, 1, 1}
	case s.Layout != nil:
		var splits []fracSplit
		layoutFracs(s.Layout, frac{0, 0, 1, 1}, "", func(string) bool { return false }, rects, map[string]frac{}, &splits)
	default:
		n := float64(len(s.Panes))
		for i, p := range s.Panes {
			rects[p.ID] = frac{float64(i) / n, 0, 1 / n, 1}
		}
	}
	var out []tillyTile
	for _, p := range s.Panes {
		r, ok := rects[p.ID]
		if !ok {
			continue
		}
		out = append(out, tillyTile{r: r, focus: p.ID == s.Focus, needs: p.Status == proto.Waiting, paneID: p.ID})
	}
	return out
}
