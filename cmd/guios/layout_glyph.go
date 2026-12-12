package main

import (
	"github.com/Gaurav-Gosain/mygo/ui"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

func (a *App) layoutGlyph(c *ui.Context, pal *palette, s *proto.Session, size float32) ui.Element {
	tiles := tillyTiles(s)
	idle := pal.textFaint.Alpha(0.45)
	cols := make([]ui.Color, len(tiles))
	for i, t := range tiles {
		cols[i] = idle
		if p := s.PaneByID(t.paneID); p != nil {
			st, _, _ := a.paneMark(p)
			switch st {
			case proto.Waiting:
				cols[i] = pal.attention
			case proto.Working:
				cols[i] = pal.accent
			case proto.Failed:
				cols[i] = pal.danger.Alpha(0.8)
			}
		}
	}
	box := ui.Box(c.Key("glyph")).Size(size, size).Shrink(0)
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		if len(tiles) == 0 {
			p.Fill(r, idle, 2)
			return
		}
		const gap = 1.5
		if glyphTooFine(tiles, r, gap) {
			drawGlyphGrid(p, r, gap, cols, idle)
			return
		}
		for i, t := range tiles {
			tr := ui.Rect{X: r.X + float32(t.r.x)*(r.W+gap), Y: r.Y + float32(t.r.y)*(r.H+gap),
				W: float32(t.r.w)*(r.W+gap) - gap, H: float32(t.r.h)*(r.H+gap) - gap}
			if tr.W > 0 && tr.H > 0 {
				p.Fill(tr, cols[i], 2)
			}
		}
	})
	return box
}

const glyphMinTile = 3

func glyphTooFine(tiles []tillyTile, r ui.Rect, gap float32) bool {
	for _, t := range tiles {
		if float32(t.r.w)*(r.W+gap)-gap < glyphMinTile || float32(t.r.h)*(r.H+gap)-gap < glyphMinTile {
			return true
		}
	}
	return false
}

func drawGlyphGrid(p *ui.Painter, r ui.Rect, gap float32, cols []ui.Color, idle ui.Color) {
	sorted := make([]ui.Color, 0, len(cols))
	for _, c := range cols {
		if c != idle {
			sorted = append(sorted, c)
		}
	}
	for _, c := range cols {
		if c == idle {
			sorted = append(sorted, c)
		}
	}
	side := 2
	if len(sorted) > 4 {
		side = 3
	}
	if n := side * side; len(sorted) > n {
		sorted = sorted[:n]
	}
	cell := (r.W - gap*float32(side-1)) / float32(side)
	for i, c := range sorted {
		x, y := i%side, i/side
		p.Fill(ui.Rect{X: r.X + float32(x)*(cell+gap), Y: r.Y + float32(y)*(cell+gap), W: cell, H: cell}, c, 1.5)
	}
}
