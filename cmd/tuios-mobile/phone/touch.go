package phone

import (
	"math"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"tuios.dev/vt"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
)

const (
	fingerSlop = 8
	pinchSlop  = 24
	swipeFar   = 110
	swipeTime  = 700 * time.Millisecond
	trailTime  = 100 * time.Millisecond
	stepWait   = 250 * time.Millisecond
	usualStep  = 3
	edgeReach  = 28
	afterTouch = 1500 * time.Millisecond
	oneFrame   = time.Second / 60
	dragFrames = 100 * time.Millisecond
	pullSpeed  = 15
	easeSpeed  = 26
)

type handKind uint8

const (
	handIdle handKind = iota
	handPress
	handScroll
	handPan
	handSide
	handSelect
	handPair
	handDone
)

type fingerAt struct {
	id     uint64
	x, y   float32
	fx, fy float32
}

type trailPoint struct {
	at time.Time
	y  float32
}

type hand struct {
	kind        handKind
	fingers     []fingerAt
	since       time.Time
	x, y        float32
	trail       []trailPoint
	did, caught bool
	extends     bool
	spread      float32
	pinched     bool
	scale       float32
}

type viewport struct {
	held       bool
	top        float32
	part       float32
	auto, most float32
}

func (v *viewport) now() float32 {
	if v.held {
		return min(max(v.top, 0), v.most)
	}
	return v.auto
}

func (v *viewport) hold(top float32) {
	v.top = min(max(top, 0), v.most)
	v.held = v.top != v.auto
}

type paneScroll struct {
	active         bool
	mode           termview.WheelMode
	x, y           int
	rest, velocity float32
	way            float32
	last           time.Time
}

type wheelStep struct {
	rows   float32
	before []string
	sent   int
	at     time.Time
}

func (m *wheelStep) reset() { *m = wheelStep{} }

func (m *wheelStep) learn(t *termview.Term, now time.Time) float32 {
	if m.before == nil {
		return 0
	}
	by := termview.Shift(m.before, t.Frame().Text())
	if by == 0 {
		if now.Sub(m.at) > 4*stepWait {
			m.before = nil
		}
		return 0
	}
	m.before = nil
	m.rows = max(1, float32(math.Round(math.Abs(float64(by)/float64(m.sent)))))
	return float32(m.sent) * (usualStep - m.rows)
}

func (v *paneView) touch(tc ui.Touch) {
	t, ps, now := v.p.Term(), &v.ps, v.c.Now()
	h, mode := &ps.hand, t.WheelMode()
	v.touched = now
	if !mode.Mouse && !mode.Alternate {
		ps.step.reset()
	}
	if tc.Phase == ui.TouchBegan {
		v.p.Used()
		v.wasChosen = v.isChosen()
		h.land(tc, now, ps, mode, v.a.term.scale.Peek())
	}
	for i := range h.fingers {
		if h.fingers[i].id == tc.ID && tc.Phase != ui.TouchCanceled {
			h.fingers[i].x, h.fingers[i].y = tc.X, tc.Y
		}
	}
	v.handStep(now)
	if tc.Phase == ui.TouchEnded || tc.Phase == ui.TouchCanceled {
		v.handLift(tc, now)
	}
	v.box.Repaint()
}

func (v *paneView) pinch(p ui.Pinch) {
	if len(v.ps.hand.fingers) > 1 || p.Scale <= 0 || p.Scale == 1 {
		return
	}
	v.a.setScale(v.a.term.scale.Peek() * p.Scale)
	v.a.saveScale()
}

func (v *paneView) longPress() {
	t, ps := v.p.Term(), &v.ps
	h := &ps.hand
	if h.kind != handPress || len(h.fingers) != 1 {
		return
	}
	f := h.fingers[0]
	at := t.PointAt(ps.cellAt(f.x, f.y))
	v.find.at = nil
	t.SelectWord(at)
	if strings.TrimSpace(t.SelectedText()) == "" {
		t.ClearSelection()
		b := v.box.Bounds()
		ps.paste = &ui.Point{X: min(max(f.x, 0), b.W), Y: min(max(f.y, 0), b.H)}
	}
	v.link = t.LinkAt(at)
	if v.link != "" && v.a.Hooks.Copy != nil {
		v.a.Hooks.Copy(v.link)
		v.a.say("Copied the link.", nil)
	}
	h.kind, h.did = handSelect, true
	h.fingers[0].fx, h.fingers[0].fy = f.x, f.y
	v.box.Repaint()
}

func (v *paneView) tick(pt *ui.Painter, rect ui.Rect) {
	t, ps, now := v.p.Term(), &v.ps, pt.Now()
	ps.scroll.rest += ps.step.learn(t, now)
	if ps.scroll.active && ps.scroll.mode.Mouse {
		ps.wheel(v.p, now, 0)
	}
	if ps.step.before != nil {
		pt.RepaintAfter(stepWait)
	}
	dt := now.Sub(ps.ticked)
	if dt <= 0 || dt > 4*oneFrame {
		dt = oneFrame
	}
	ps.ticked = now
	rolls := v.pullEdge(rect, now, dt)
	rolls = ps.coast(v.p, now, pt.ReduceMotion()) || rolls
	rolls = ps.settle(t, dt) || rolls
	if rolls || v.dragged(now) {
		pt.AnimationFrame()
	}
}

func (v *paneView) dragged(now time.Time) bool {
	return len(v.ps.hand.fingers) > 0 && now.Sub(v.touched) < dragFrames
}

func (v *paneView) pullEdge(rect ui.Rect, now time.Time, dt time.Duration) bool {
	t, ps := v.p.Term(), &v.ps
	h, m := &ps.hand, t.WheelMode()
	if h.kind != handSelect || !h.extends || len(h.fingers) == 0 || m.Mouse || m.Alternate {
		return false
	}
	f, by := h.fingers[0], pullSpeed*float32(dt.Seconds())
	switch {
	case f.y < edgeReach:
	case f.y > rect.H-edgeReach:
		by = -by
	default:
		return false
	}
	ps.move(v.p, now, by)
	t.Extend(t.PointAt(ps.cellAt(f.x, f.y)))
	return true
}

func (h *hand) land(tc ui.Touch, now time.Time, ps *paneState, mode termview.WheelMode, scale float32) {
	f := fingerAt{id: tc.ID, x: tc.X, y: tc.Y, fx: tc.StartX, fy: tc.StartY}
	ps.paste = nil
	if len(h.fingers) == 0 {
		caught := ps.scroll.velocity != 0
		ps.scroll = paneScroll{active: true, mode: mode}
		*h = hand{kind: handPress, fingers: []fingerAt{f}, since: now, caught: caught, trail: []trailPoint{{now, tc.StartY}}}
		return
	}
	h.fingers = append(h.fingers, f)
	h.did = true
	ps.scroll = paneScroll{}
	if len(h.fingers) == 2 && h.kind != handSelect {
		h.kind, h.spread, h.pinched, h.scale = handPair, h.apart(), false, scale
		for i := range h.fingers {
			h.fingers[i].fx, h.fingers[i].fy = h.fingers[i].x, h.fingers[i].y
		}
		return
	}
	h.kind = handDone
}

func (h *hand) apart() float32 {
	a, b := h.fingers[0], h.fingers[1]
	return float32(math.Hypot(float64(a.x-b.x), float64(a.y-b.y)))
}

func (h *hand) moved() float32 {
	a, b := h.fingers[0], h.fingers[1]
	return float32(math.Hypot(float64(a.x-a.fx+b.x-b.fx), float64(a.y-a.fy+b.y-b.fy))) / 2
}

func (v *paneView) handStep(now time.Time) {
	ps, t := &v.ps, v.p.Term()
	h := &ps.hand
	if len(h.fingers) == 0 {
		return
	}
	f := h.fingers[0]
	dx, dy := f.x-f.fx, f.y-f.fy
	if h.kind == handPress && math.Hypot(float64(dx), float64(dy)) >= fingerSlop {
		h.did = true
		h.x, h.y = past(f.fx, dx), past(f.fy, dy)
		switch {
		case abs(dy) >= abs(dx):
			h.kind = handScroll
			if m := t.WheelMode(); m.Mouse || m.Alternate {
				t.ClearSelection()
			}
		case ps.overflowX:
			h.kind = handPan
		default:
			h.kind = handSide
		}
	}
	switch h.kind {
	case handScroll:
		if f.y == h.y || ps.cellH <= 0 {
			return
		}
		ps.scroll.x, ps.scroll.y = ps.cellAt(f.x, f.y)
		ps.move(v.p, now, (f.y-h.y)/ps.cellH)
		h.y = f.y
		h.trail = append(h.trail, trailPoint{now, f.y})
		if len(h.trail) > 32 {
			h.trail = h.trail[1:]
		}
	case handPan:
		ps.panX -= f.x - h.x
		h.x = f.x
	case handSelect:
		h.extends = h.extends || math.Hypot(float64(dx), float64(dy)) >= fingerSlop
		if !h.extends {
			return
		}
		t.Extend(t.PointAt(ps.cellAt(f.x, f.y)))
	case handPair:
		if len(h.fingers) != 2 || h.spread <= 0 {
			return
		}
		apart := h.apart()
		ratio := apart / h.spread
		if by := abs(apart - h.spread); !h.pinched && (by < pinchSlop || by < h.moved()) {
			if h.moved() >= fingerSlop && abs(dy) > abs(dx) {
				h.kind, h.x, h.y = handScroll, past(f.fx, dx), past(f.fy, dy)
				ps.scroll = paneScroll{active: true, mode: t.WheelMode()}
			}
			return
		}
		if !h.pinched {
			h.pinched, h.spread, ratio = true, apart, 1
		}
		scale := min(max(h.scale*ratio, 0.5), 2.5)
		was := v.a.term.scale.Peek()
		v.a.setScale(float32(math.Round(float64(scale*2*termSize))) / (2 * termSize))
		if v.a.term.scale.Peek() != was {
			v.a.feel(FeelStep)
		}
	}
}

func past(from, by float32) float32 {
	return from + min(max(by, -fingerSlop), fingerSlop)
}

func (v *paneView) handLift(tc ui.Touch, now time.Time) {
	ps := &v.ps
	h := &ps.hand
	i := -1
	for j := range h.fingers {
		if h.fingers[j].id == tc.ID {
			i = j
		}
	}
	if i < 0 {
		return
	}
	f, was, did := h.fingers[i], h.kind, h.did
	canceled := tc.Phase == ui.TouchCanceled
	swipe := ""
	switch {
	case canceled:
		h.did = true
		ps.scroll = paneScroll{}
		h.kind = handDone
	case h.kind == handScroll:
		ps.flick(h.speed(now), now)
	case h.kind == handSide:
		dx, dy := f.x-f.fx, f.y-f.fy
		if abs(dx) >= max(swipeFar, v.box.Bounds().W*0.2) && abs(dy) < abs(dx)/3 && now.Sub(h.since) <= swipeTime {
			swipe = appui.GestureSwipeRight
			if dx < 0 {
				swipe = appui.GestureSwipeLeft
			}
		}
	case h.kind == handPair && h.pinched:
		v.a.saveScale()
	case h.kind == handPair && !h.pinched && len(h.fingers) == 2:
		one, two := h.fingers[0], h.fingers[1]
		dx, dy := min(one.x-one.fx, two.x-two.fx), max(abs(one.y-one.fy), abs(two.y-two.fy))
		g := appui.GestureSwipe2Right
		if one.x < one.fx {
			dx, g = min(one.fx-one.x, two.fx-two.x), appui.GestureSwipe2Left
		}
		if dx >= swipeFar && dy < dx/2 && now.Sub(h.since) <= swipeTime {
			swipe = g
		}
	}
	h.fingers = append(h.fingers[:i], h.fingers[i+1:]...)
	switch {
	case len(h.fingers) == 0:
		h.kind = handIdle
	case h.kind != handSelect || i == 0:
		h.kind = handDone
	}
	switch {
	case swipe != "":
		v.a.paneGesture(v.r, swipe)
	case was == handPress && !did && !canceled:
		v.tap(ps.cellAt(f.x, f.y))
	}
}

func (h *hand) speed(now time.Time) float32 {
	n := len(h.trail)
	if n < 2 || now.Sub(h.trail[n-1].at) > trailTime/2 {
		return 0
	}
	first := n - 1
	for first > 0 && now.Sub(h.trail[first-1].at) <= trailTime {
		first--
	}
	last := h.trail[n-1]
	dt := last.at.Sub(h.trail[first].at).Seconds()
	if dt <= 0 {
		return 0
	}
	return (last.y - h.trail[first].y) / float32(dt)
}

func (ps *paneState) move(p Pane, now time.Time, rows float32) {
	t, v := p.Term(), &ps.view
	program := ps.scroll.mode.Mouse || ps.scroll.mode.Alternate
	if !program && rows < 0 {
		rows = ps.history(t, rows)
	}
	if top := v.now(); rows > 0 && top > 0 {
		by := min(top, rows)
		v.hold(top - by)
		rows -= by
	} else if rows < 0 && top < v.most {
		by := min(v.most-top, -rows)
		v.hold(top + by)
		rows += by
	}
	switch {
	case rows == 0:
		t.ScrollBy(0)
	case program:
		ps.wheel(p, now, rows)
	case rows > 0:
		if ps.history(t, rows) > 0 {
			ps.scroll.velocity = 0
		}
	default:
		ps.scroll.velocity = 0
	}
}

func (ps *paneState) history(t *termview.Term, rows float32) float32 {
	at, v := t.Offset(), &ps.view
	if at == 0 {
		v.part = 0
	}
	want := float32(at) - v.part + rows
	to := min(max(want, 0), float32(t.History()))
	whole := int(math.Ceil(float64(to)))
	v.part = float32(whole) - to
	t.ScrollBy(whole - at)
	if whole > 0 {
		v.held, v.top = v.auto != 0, 0
	}
	return want - to
}

func (ps *paneState) wheel(p Pane, now time.Time, rows float32) {
	s, m := &ps.scroll, &ps.step
	s.rest += rows
	if rows != 0 {
		s.way = rows
	}
	step := float32(1)
	first := false
	if s.mode.Mouse {
		first = rows != 0 && m.rows == 0 && m.before == nil
		if m.rows == 0 && m.before != nil && now.Sub(m.at) < stepWait {
			return
		}
		if step = m.rows; step == 0 {
			step = usualStep
		}
	}
	n := int(math.Round(float64(s.rest / step)))
	if first {
		n = int(math.Round(float64(min(max(s.rest, -1), 1))))
	}
	if n == 0 || s.mode.Mouse && float32(n)*s.way <= 0 {
		return
	}
	if first {
		m.before, m.sent, m.at = p.Term().Frame().Text(), 0, now
	}
	b, ok := p.Term().Swipe(n, s.x, s.y, s.mode)
	if !ok {
		*s = paneScroll{}
		m.before = nil
		return
	}
	m.sent += n
	s.rest -= float32(n) * step
	if len(b) > 0 {
		p.Send(b)
	}
}

func (ps *paneState) flick(speed float32, now time.Time) {
	if ps.cellH <= 0 || !ps.scroll.active {
		return
	}
	limit := float32(400)
	if ps.scroll.mode.Mouse || ps.scroll.mode.Alternate {
		limit = 90
	}
	v := speed / ps.cellH
	if abs(v) < 3 {
		return
	}
	ps.scroll.velocity = min(limit, max(-limit, v))
	ps.scroll.last = now
}

func (ps *paneState) coast(p Pane, now time.Time, still bool) bool {
	k := &ps.scroll
	if k.velocity == 0 {
		return false
	}
	dt := now.Sub(k.last).Seconds()
	if dt > 1 || still {
		*k = paneScroll{}
		return false
	}
	if dt <= 0 {
		return true
	}
	friction := 2.0
	if k.mode.Mouse || k.mode.Alternate {
		friction = 4
	}
	decay := float32(math.Exp(-friction * dt))
	rows := k.velocity * (1 - decay) / float32(friction)
	k.velocity *= decay
	k.last = now
	if abs(k.velocity) < 1.5 {
		k.velocity = 0
	}
	ps.move(p, now, rows)
	return true
}

func (ps *paneState) settle(t *termview.Term, dt time.Duration) bool {
	v := &ps.view
	if len(ps.hand.fingers) > 0 || ps.scroll.velocity != 0 {
		return false
	}
	moves, part := false, float32(1-math.Exp(-easeSpeed*dt.Seconds()))
	ease := func(at float32) float32 {
		to := float32(math.Round(float64(at)))
		if abs(to-at) < 0.05 {
			return to
		}
		moves = true
		return at + (to-at)*part
	}
	if t.Offset() == 0 {
		v.part = 0
		if v.held {
			v.hold(ease(v.now()))
		}
		return moves
	}
	if v.part = ease(v.part); v.part == 1 {
		v.part = 0
		t.ScrollBy(-1)
	}
	return moves
}

func (ps *paneState) follow(t *termview.Term) {
	ps.scroll = paneScroll{}
	t.ScrollToBottom()
	ps.live(t)
}

func (ps *paneState) live(t *termview.Term) {
	if n := t.Ends(); n != ps.ends {
		ps.ends = n
		ps.view.held, ps.view.part = false, 0
	}
}

func (v *paneView) tap(x, y int) {
	t := v.p.Term()
	switch {
	case v.ps.hand.caught:
	case t.HasSelection():
		t.ClearSelection()
	case v.take():
	case t.WantsMouse():
		v.p.Send(t.Mouse(vt.MouseClick{X: x, Y: y, Button: vt.MouseLeft}))
		v.p.Send(t.Mouse(vt.MouseRelease{X: x, Y: y, Button: vt.MouseLeft}))
		v.write()
	default:
		if url := t.LinkAt(t.PointAt(x, y)); url != "" {
			v.c.OpenURL(url)
			return
		}
		v.write()
	}
}

func abs(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}
