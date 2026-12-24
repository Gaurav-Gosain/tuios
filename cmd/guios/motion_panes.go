package main

import (
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"
)

type paneMatch struct{ id string }

func paneTransition(id string) ui.ElementTransition {
	return ui.ElementTransition{Animation: &motionLayout, Colors: true, Match: paneMatch{id}}
}

type motionWatch struct {
	view, layout string
	last, now    map[string]bool
	placed       map[string]bool
	width        map[string]float32
	tiles        map[string]*tileAnim
	moved        bool
	dragging     string
	ghost        paneGhost
	landing      paneGhost
	guess        guessShown
	top          string
}

func (m *motionWatch) isNew(id string) bool { return m.last != nil && !m.last[id] }

func (a *App) watchPanes(view, layout string) {
	m := &a.motion
	if view != m.view {
		m.last, m.top, m.tiles, m.moved = nil, "", nil, false
	} else {
		m.last = m.now
		if layout != m.layout {
			holdLeases(motionLayout.Duration + 40*time.Millisecond)
		}
	}
	m.view, m.layout, m.now, m.placed, m.width = view, layout, map[string]bool{}, map[string]bool{}, map[string]float32{}
	m.dragging = ""
}

func (m *motionWatch) notePane(id string) {
	if m.now != nil {
		m.now[id] = true
	}
}

type guessShown struct {
	id string
	at frac
}

type paneGhost struct {
	pane string
	at   frac
	when time.Time
}
