package app

import (
	"slices"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

const (
	crewGlideFor   = 260 * time.Millisecond
	crewSwitchWide = len(" Line  Machines  Time ")
)

type crewGlide struct {
	at   time.Time
	from map[string]crewPlaceBox
}

var crewLayoutNames = [...]struct{ layout, label, note string }{
	{config.AgentsMapLine, "Line", "who works for whom"},
	{config.AgentsMapMachines, "Machines", "who works where"},
	{config.AgentsMapTime, "Time", "what happened when"},
}

func (m *OS) crewLayout() string {
	if l := m.Inbox.ck.mp.layout; l != "" {
		return l
	}
	if m.UserConfig == nil {
		return config.AgentsMapLine
	}
	return m.UserConfig.Agents.MapLayoutMode()
}

func (m *OS) crewLayoutLabel() string {
	for _, n := range crewLayoutNames {
		if n.layout == m.crewLayout() {
			return n.label
		}
	}
	return "Map"
}

func (m *OS) crewSetLayout(layout string) {
	mp := &m.Inbox.ck.mp
	if layout == m.crewLayout() || !slices.Contains(config.AgentsMapLayouts, layout) {
		return
	}
	mp.glide = crewGlide{}
	if mp.model != nil && len(mp.boxes) > 0 && m.Settings.MotionAllows(config.MotionBasic) {
		mp.glide = crewGlide{at: time.Now(), from: make(map[string]crewPlaceBox, len(mp.boxes))}
		for _, b := range mp.boxes {
			mp.glide.from[mp.model.nodes[b.node].key] = b
		}
	}
	mp.layout, mp.hall, mp.reach = layout, nil, 0
	m.cockpitTouch()
	m.saveSidebarState()
}

func (m *OS) crewNextLayout() {
	all := config.AgentsMapLayouts
	m.crewSetLayout(all[(slices.Index(all, m.crewLayout())+1)%len(all)])
}

func (m *OS) crewReach(by int) {
	mp := &m.Inbox.ck.mp
	if m.crewLayout() != config.AgentsMapTime {
		if by > 0 {
			m.crewSetLayout(config.AgentsMapTime)
		}
		return
	}
	at := mp.spanAt + by
	if at < 0 || at >= len(crewSpans) {
		return
	}
	mp.reach += by
	m.cockpitTouch()
}

func (m *OS) drawCrewSwitch(c *ckCanvas, l ckLook, x, y, top, right int) int {
	ck := &m.Inbox.ck
	pal := l.pal
	now := m.crewLayout()
	if x+crewSwitchWide > right {
		return x
	}
	x--
	for _, n := range crewLayoutNames {
		w := len(n.label) + 2
		ink := ckSeg{t: " " + n.label + " ", fg: pal.FgDim}
		if n.layout == now {
			ink.fg, ink.attrs = pal.AccentBright, ckBold
			c.fill(x, y, w, 1, pal.Ground(ckOn, l.panel))
		}
		c.text(x, y, 0, ink)
		if n.layout == now {
			c.mark(pal, x, y, w, 1, ckOn)
		}
		ck.hits = append(ck.hits, ckHit{x0: x, y0: top + y, x1: x + w, y1: top + y + 1, kind: ckHitAction, action: "map:" + n.layout})
		x += w
	}
	return x + 2
}

func (p *crewPen) wipe(x, y, w, h int) {
	p.c.fill(x, y, w, h, p.l.canvas)
	for j := max(y, 0); j < min(y+h, p.h); j++ {
		clear(p.cells[j*p.w+max(x, 0) : j*p.w+min(x+w, p.w)])
	}
}

func (p *crewPen) glide(y0, y1 int) {
	g := &p.m.Inbox.ck.mp.glide
	if g.at.IsZero() {
		return
	}
	t := float64(p.now.Sub(g.at)) / float64(crewGlideFor)
	if t >= 1 {
		return
	}
	t = 1 - max(t, 0)
	t = 1 - t*t*t
	p.wipe(0, y0, p.w, y1-y0)
	mid := func(a, b int) int { return a + int(float64(b-a)*t+0.5) }
	ghost := func(b crewPlaceBox) {
		n := &p.mod.nodes[b.node]
		a, ok := g.from[n.key]
		if !ok {
			return
		}
		x, y := mid(a.x0, b.x0), mid(a.y0, b.y0)
		w, h := mid(a.x1-a.x0, b.x1-b.x0), mid(a.y1-a.y0, b.y1-b.y0)
		on := b.node == p.sel
		if h < 3 {
			g, ink := p.l.ckMark(n.e.State, n.e.DoneSeen)
			name := p.nameInk(n)
			name.t = ckTrunc(p.titleOf(n), 20)
			if on {
				name.fg = p.l.pal.AccentBright
			}
			p.wipe(x, y, min(ckWidth(name)+4, p.w-x), 1)
			p.put(x+1, y, min(x+w, p.w-1), ckSeg{t: g + " ", fg: ink}, name)
			return
		}
		p.wipe(x, y, w, h)
		ink := p.edgeInk(n)
		if on {
			ink = p.l.pal.AccentBright
		}
		p.frame(x, y, w, h, crewLineCard, ink)
		p.titleLine(n, x+1, y, w-2)
	}
	last := make(map[int]crewPlaceBox, len(p.mod.nodes))
	for _, b := range p.m.Inbox.ck.mp.boxes {
		last[b.node] = b
	}
	for pass := range 3 {
		for i := range p.mod.nodes {
			b, ok := last[i]
			at := 0
			if b.y1-b.y0 >= 3 {
				at = 1
			}
			if i == p.sel {
				at = 2
			}
			if ok && at == pass {
				ghost(b)
			}
		}
	}
}
