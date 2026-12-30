package app

import (
	"image/color"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const (
	crewPulseFor   = 900 * time.Millisecond
	crewFlashFor   = 700 * time.Millisecond
	crewPulseGap   = 250 * time.Millisecond
	crewPulseFresh = 10 * time.Second
	crewPulseMost  = 12
	crewTrail      = 9
	crewMotionStep = time.Second / 30
)

type crewPulse struct {
	from, to string
	kind     string
	at       time.Time
}

type crewFlash struct {
	kind string
	at   time.Time
}

func (f crewFlash) gone(now time.Time) float64 {
	t := min(max(float64(now.Sub(f.at))/float64(crewFlashFor), 0), 1)
	return t * t * (3 - 2*t)
}

func (m *OS) crewPulse(h *crewHost, events []session.CrewEvent) {
	mp := &m.Inbox.ck.mp
	if len(events) == 0 || !m.Settings.MotionAllows(config.MotionBasic) {
		return
	}
	start := time.Now()
	at := h.sampled
	if at == 0 {
		at = start.UnixNano()
	}
	for _, e := range events {
		if !crewEventTold(e) || at-e.At > int64(crewPulseFresh) || len(mp.pulses) >= crewPulseMost {
			continue
		}
		if e.Kind == "mail" && e.FromHost != "" {
			if mp.model == nil {
				continue
			}
			if _, i := mp.model.linkedSender(e); i < 0 {
				continue
			}
		}
		mp.pulses = append(mp.pulses, crewPulse{from: crewEnd(e.From), to: crewEnd(e.To), kind: e.Kind, at: start})
		start = start.Add(crewPulseGap)
	}
}

func (m *OS) crewMoves() bool {
	mp := &m.Inbox.ck.mp
	return mp.on && m.ShowInbox && (len(mp.pulses)+len(mp.flash) > 0 || !mp.glide.at.IsZero())
}

func (m *OS) stepCrewMotion(now time.Time) (bool, tea.Cmd) {
	mp := &m.Inbox.ck.mp
	if !mp.glide.at.IsZero() && now.Sub(mp.glide.at) >= crewGlideFor {
		mp.glide = crewGlide{}
	}
	keep := mp.pulses[:0]
	for _, p := range mp.pulses {
		if now.Sub(p.at) < crewPulseFor {
			keep = append(keep, p)
			continue
		}
		if mp.model == nil {
			continue
		}
		if i := mp.model.node(p.to); i >= 0 {
			if mp.flash == nil {
				mp.flash = map[string]crewFlash{}
			}
			mp.flash[mp.model.nodes[i].key] = crewFlash{kind: p.kind, at: now}
		}
	}
	mp.pulses = keep
	for k, f := range mp.flash {
		if now.Sub(f.at) >= crewFlashFor {
			delete(mp.flash, k)
		}
	}
	m.cockpitTouch()
	return true, nil
}

func (p *crewPen) kindInk(kind string) color.Color {
	switch kind {
	case "ended", "answer":
		return p.l.pal.Success
	case "question":
		return p.l.pal.Attention
	}
	return p.l.pal.Fg
}

func (p *crewPen) flashInk(f crewFlash) color.Color { return p.kindInk(f.kind) }

func (p *crewPen) wayTo(i int) []crewPoint {
	mp := &p.m.Inbox.ck.mp
	var chain []int
	for q := i; q >= 0; q = p.mod.nodes[q].up {
		if len(mp.routes[q]) > 0 {
			chain = append(chain, q)
		}
	}
	var out []crewPoint
	for k := len(chain) - 1; k >= 0; k-- {
		for _, pt := range mp.routes[chain[k]] {
			if n := len(out); n == 0 || out[n-1] != pt {
				out = append(out, pt)
			}
		}
	}
	return out
}

func crewSpread(pts []crewPoint) []crewPoint {
	var out []crewPoint
	for i := 0; i+1 < len(pts); i++ {
		a, b := pts[i], pts[i+1]
		if a.x != b.x && a.y != b.y {
			out = append(out, a)
			continue
		}
		for a != b {
			out = append(out, a)
			a.x += min(max(b.x-a.x, -1), 1)
			a.y += min(max(b.y-a.y, -1), 1)
		}
	}
	if n := len(pts); n > 0 {
		out = append(out, pts[n-1])
	}
	return out
}

func (p *crewPen) travel(from, to string) []crewPoint {
	var a, b []crewPoint
	if i := p.mod.node(from); i >= 0 {
		a = crewSpread(p.wayTo(i))
	} else if from != "" {
		return nil
	}
	if i := p.mod.node(to); i >= 0 {
		b = crewSpread(p.wayTo(i))
	} else if to != "" {
		return nil
	}
	same := 0
	for same < len(a) && same < len(b) && a[same] == b[same] {
		same++
	}
	var out []crewPoint
	for i := len(a) - 1; i >= max(same-1, 0); i-- {
		out = append(out, a[i])
	}
	return append(out, b[same:]...)
}

func (p *crewPen) drawPulses() {
	for _, f := range p.m.Inbox.ck.mp.pulses {
		t := float64(p.now.Sub(f.at)) / float64(crewPulseFor)
		if t < 0 || t >= 1 {
			continue
		}
		way := p.travel(f.from, f.to)
		if len(way) < 2 {
			continue
		}
		t = t * t * (3 - 2*t)
		head := int(t * float64(len(way)-1))
		ink := p.kindInk(f.kind)
		for k := crewTrail; k >= 0; k-- {
			i := head - k
			if i < 0 {
				continue
			}
			at := way[i]
			if at.x < 0 || at.y < 0 || at.x >= p.w || at.y >= p.h {
				continue
			}
			c := &p.cells[at.y*p.w+at.x]
			if c.mask == 0 || c.lock {
				continue
			}
			if k == 0 {
				g := "●"
				if p.l.ascii {
					g = "o"
				}
				p.text(at.x, at.y, 0, g, ink)
				continue
			}
			c.ink = p.mix(ink, c.ink, float64(k)/float64(crewTrail+1))
		}
	}
}
