package trpserver

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	kcell "tuios.dev/cell"
	"tuios.dev/trp/frame"
	"tuios.dev/trp/msg"
	"tuios.dev/trp/session"
	"tuios.dev/trp/state"
	"tuios.dev/trp/transport"
	"tuios.dev/vt"
	"tuios.dev/vt/snapshot"

	tuiosession "github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/trplink"
)

const (
	stateLagBytes    = 16 << 10
	stateLagSlack    = 150 * time.Millisecond
	stateMaxDatagram = 1000
	maxMarks         = 1024
	floodWindow      = 200 * time.Millisecond
	floodBytes       = 64 << 10
	kickFor          = 15 * time.Millisecond
	kickInterval     = 3 * time.Millisecond
)

type outMark struct {
	end uint64
	at  time.Time
}

type paneView struct {
	pane string
	key  string
	ring *session.OutputRing

	mu       sync.Mutex
	term     vt.Terminal
	rows     rowReader
	marks    []outMark
	lastOut  time.Time
	ackOut   uint64
	ackSeq   uint64
	primed   bool
	resized  bool
	inState  bool
	notify   chan struct{}
	cutAt    uint64
	cutFrame []byte

	rateAt    time.Time
	rateBytes int
	flood     bool
	kickAt    time.Time
}

func newPaneView(id uint64, pane string, ring *session.OutputRing) *paneView {
	return &paneView{pane: pane, key: trplink.PaneKey(id, pane), ring: ring, notify: make(chan struct{})}
}

func (v *paneView) wakeLocked() {
	close(v.notify)
	v.notify = make(chan struct{})
}

func (v *paneView) write(data []byte) {
	v.mu.Lock()
	defer v.mu.Unlock()
	_, _ = v.ring.Write(data)
	now := time.Now()
	v.lastOut = now
	if now.Sub(v.rateAt) >= floodWindow {
		v.rateAt, v.rateBytes = now, 0
	}
	v.rateBytes += len(data)
	v.flood = v.rateBytes >= floodBytes
	end := v.ring.End()
	if n := len(v.marks); n > 0 && now.Sub(v.marks[n-1].at) < 5*time.Millisecond {
		v.marks[n-1].end = end
	} else {
		if n >= maxMarks {
			v.marks = append(v.marks[:0], v.marks[n/2:]...)
		}
		v.marks = append(v.marks, outMark{end: end, at: now})
	}
	if v.term != nil {
		_, _ = v.term.Write(data)
		_ = v.term.TakeResponses()
	}
	v.wakeLocked()
}

func (v *paneView) noteImage() {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.term != nil && (v.cutFrame == nil || v.cutAt < v.ring.Start()) {
		v.cutAt, v.cutFrame = v.ring.End(), keyframe(v.term)
	}
	v.wakeLocked()
}

func (v *paneView) cursor() (x, y int, ok bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.term == nil {
		return 0, 0, false
	}
	p := v.term.CursorPosition()
	return p.X, p.Y, true
}

func (v *paneView) layOutImage(keys string) {
	cmd, err := vt.ParseKittyHeader([]byte(keys))
	if err != nil {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if r, ok := v.term.(interface{ ReserveKittyPlacement(*vt.KittyCommand) }); ok {
		r.ReserveKittyPlacement(cmd)
		v.wakeLocked()
	}
}

func (v *paneView) cutLocked() (uint64, []byte) {
	if v.cutFrame != nil && v.cutAt < v.ring.Start() {
		v.cutFrame = nil
	}
	return v.cutAt, v.cutFrame
}

func (v *paneView) resize(w, h int) {
	if w <= 0 || h <= 0 {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.term == nil {
		v.term = newViewTerm(w, h)
	} else if v.term.Width() == w && v.term.Height() == h {
		return
	} else {
		v.term.Resize(w, h)
	}
	v.resized = true
	v.wakeLocked()
}

func (v *paneView) primeEarly(st *tuiosession.TerminalState) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.primed {
		v.primeLocked(st)
	}
}

func (v *paneView) prime(st *tuiosession.TerminalState) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.primeLocked(st)
}

func (v *paneView) primeLocked(st *tuiosession.TerminalState) {
	if st == nil || st.Width <= 0 || st.Height <= 0 {
		return
	}
	screenOnly := *st
	screenOnly.PackedScrollback = nil
	screenOnly.Scrollback = nil
	v.primed = true
	if v.term == nil || v.term.Width() != st.Width || v.term.Height() != st.Height {
		v.term = newViewTerm(st.Width, st.Height)
	}
	if err := snapshot.Apply(v.term, &screenOnly); err != nil {
		v.term = nil
		return
	}
	_ = v.term.TakeResponses()
	v.resized = true
	v.wakeLocked()
}

func (v *paneView) ack(a *msg.PaneStateAck) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if a.Output > v.ackOut && a.Output <= v.ring.End() {
		v.ackOut = a.Output
	}
	if a.Seq > v.ackSeq {
		v.ackSeq = a.Seq
	}
	if v.cutFrame != nil && v.ackOut > v.cutAt {
		v.cutFrame = nil
	}
	v.wakeLocked()
}

func (v *paneView) kick() {
	v.mu.Lock()
	v.kickAt = time.Now()
	v.mu.Unlock()
}

func (v *paneView) flooding(now time.Time) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.floodingLocked(now)
}

func (v *paneView) floodingLocked(now time.Time) bool {
	return v.flood && now.Sub(v.lastOut) < floodWindow
}

func (v *paneView) behind(now time.Time, minRTT time.Duration) (bool, time.Duration) {
	v.mu.Lock()
	defer v.mu.Unlock()
	end := v.ring.End()
	if v.term != nil && v.floodingLocked(now) && v.cutFrame == nil {
		return true, 0
	}
	if v.term == nil || end-v.ackOut < stateLagBytes || v.cutFrame != nil {
		return false, 0
	}
	limit := minRTT + stateLagSlack
	for _, m := range v.marks {
		if m.end > v.ackOut {
			age := now.Sub(m.at)
			if age > limit {
				return true, 0
			}
			return false, limit - age
		}
	}
	return false, 0
}

func (v *paneView) enterState() (uint64, []byte, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if at, rp := v.cutLocked(); rp != nil {
		return at, rp, false
	}
	v.inState = true
	return 0, nil, true
}

func (v *paneView) setInState(on bool) {
	v.mu.Lock()
	v.inState = on
	v.mu.Unlock()
}

func (v *paneView) serve(ctx context.Context, lc *linkConn, a *attachment, from uint64) {
	var replay []byte
	v.mu.Lock()
	inState := v.inState
	v.mu.Unlock()
	for ctx.Err() == nil {
		if !inState {
			behind, ok := v.serveOutput(ctx, lc, a, from, replay)
			if !ok {
				return
			}
			if !behind {
				return
			}
			at, rp, on := v.enterState()
			if !on {
				from, replay = at, rp
				a.cs.s.cfg.Logf("trp: pane %s holds an image the client has not seen, sending output from %d", v.pane, at)
				continue
			}
			inState = true
			if v.flooding(time.Now()) {
				a.cs.s.cfg.Logf("trp: pane %s floods, sending screen state from output %d", v.pane, v.ring.End())
			} else {
				a.cs.s.cfg.Logf("trp: pane %s fell behind, sending screen state from output %d", v.pane, v.ring.End())
			}
			continue
		}
		at, rp, ok := v.serveState(ctx, lc, a)
		if !ok {
			return
		}
		from, replay, inState = at, rp, false
		v.setInState(false)
		a.cs.s.cfg.Logf("trp: pane %s caught up, sending output from %d", v.pane, at)
	}
}

func (v *paneView) serveOutput(ctx context.Context, lc *linkConn, a *attachment, from uint64, replay []byte) (behind, ok bool) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	st, err := session.OpenStream(ctx, lc.c, session.StreamOpen{Family: uint32(frame.FamilyPaneOutput), Pane: v.pane, Transfer: a.id}, nil)
	if err != nil {
		return false, false
	}
	errc := make(chan error, 1)
	go func() {
		errc <- session.ServePaneOutputRefs(ctx, st, session.PaneOutputServe{Pane: v.pane, Ring: v.ring, Seq: from, Replay: replay, Image: func(ref session.ImageRef) session.ImageRef { return a.imageFor(lc, ref) }, InputAck: a.outputAcks(lc, v.pane)})
	}()
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	for {
		v.mu.Lock()
		wake := v.notify
		v.mu.Unlock()
		late, wait := v.behind(time.Now(), lc.c.RTTStats().Min)
		if late {
			cancel()
			st.Abort(session.CodeOK)
			<-errc
			return true, true
		}
		var tick <-chan time.Time
		if wait > 0 {
			timer.Reset(wait + time.Millisecond)
			tick = timer.C
		}
		select {
		case err := <-errc:
			if errors.Is(err, session.ErrOutputOverrun) {
				st.Abort(session.CodeOK)
				return true, true
			}
			_ = st.Close()
			return false, false
		case <-wake:
		case <-tick:
		}
	}
}

func (v *paneView) serveState(ctx context.Context, lc *linkConn, a *attachment) (uint64, []byte, bool) {
	var st transport.Stream
	var sw *frame.Writer
	defer func() {
		if st != nil {
			_ = st.Close()
		}
	}()
	v.mu.Lock()
	v.ackSeq = 0
	v.mu.Unlock()
	sent := map[uint64]*state.Screen{}
	var base, last *state.Screen
	var baseSeq, lastSeq uint64
	var lastAt, progressAt time.Time
	bigInFlight := false
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	for {
		now := time.Now()
		rtt := lc.c.RTTStats()
		srtt := rtt.Smoothed
		if srtt == 0 {
			srtt = 100 * time.Millisecond
		}
		interval := min(max(srtt/2, 20*time.Millisecond), 250*time.Millisecond)
		rto := max(2*srtt, 100*time.Millisecond)
		quiet := max(srtt, 200*time.Millisecond)

		v.mu.Lock()
		if at, rp := v.cutLocked(); rp != nil {
			v.mu.Unlock()
			return at, rp, true
		}
		wake := v.notify
		if s := sent[v.ackSeq]; s != nil && v.ackSeq > baseSeq {
			base, baseSeq, progressAt = s, v.ackSeq, now
			for seq := range sent {
				if seq < baseSeq {
					delete(sent, seq)
				}
			}
			if baseSeq == lastSeq && base == last {
				bigInFlight = false
			}
		}
		end := v.ring.End()
		quietFor := now.Sub(v.lastOut)
		kicked := now.Sub(v.kickAt) < kickFor
		cur := last
		if v.term == nil {
			v.mu.Unlock()
			return end, nil, true
		}
		if last == nil || end != lastSeq || v.resized {
			cur = screenOf(v.term, &v.rows)
			v.resized = false
		}
		v.mu.Unlock()

		if base != nil && baseSeq == end && base == cur && quietFor >= quiet {
			v.mu.Lock()
			at := v.ring.End()
			var replay []byte
			if at == end {
				replay = keyframe(v.term)
			}
			v.mu.Unlock()
			if replay != nil {
				return at, replay, true
			}
			continue
		}

		changed := last == nil || cur != last && !cur.Equal(last)
		waitAck := last != nil && (baseSeq != lastSeq || base != last)
		var due time.Duration
		switch {
		case changed && kicked:
			due = kickInterval - now.Sub(lastAt)
		case changed && !bigInFlight:
			due = interval - now.Sub(lastAt)
		case waitAck:
			due = rto - now.Sub(lastAt)
		default:
			due = time.Hour
		}
		if due <= 0 {
			if !progressAt.IsZero() && now.Sub(progressAt) > 4*rto {
				base, baseSeq = nil, 0
			}
			if !changed {
				cur = last
			}
			ps := state.Diff(v.key, base, baseSeq, cur, end)
			fr, err := frame.Append(nil, frame.TypePaneState, ps.AppendProto(nil))
			if err != nil {
				return 0, nil, false
			}
			big := len(fr) > stateMaxDatagram
			if !big {
				big = lc.c.SendDatagram(fr) != nil
			}
			if big {
				if st == nil {
					st, err = session.OpenStream(ctx, lc.c, session.StreamOpen{Family: uint32(frame.FamilyPaneState), Pane: v.pane, Transfer: a.id}, nil)
					if err != nil {
						return 0, nil, false
					}
					sw = frame.NewWriter(st)
				}
				if sw.WriteFrame(frame.TypePaneState, ps.AppendProto(nil)) != nil {
					return 0, nil, false
				}
			}
			bigInFlight = big
			sent[end] = cur
			if progressAt.IsZero() {
				progressAt = now
			}
			last, lastSeq, lastAt = cur, end, now
			continue
		}
		if base != nil && baseSeq == end && base == cur {
			due = min(due, quiet-quietFor)
		}
		timer.Reset(max(due, time.Millisecond))
		select {
		case <-ctx.Done():
			return 0, nil, false
		case <-wake:
		case <-timer.C:
		}
	}
}

func newViewTerm(w, h int) vt.Terminal {
	t := vt.NewWithScrollback(w, h, 1)
	if d, ok := t.(interface{ DiscardScrollback() }); ok {
		d.DiscardScrollback()
	}
	return t
}

func keyframe(t vt.Terminal) []byte {
	st, finish := snapshot.CapturePacked(t, t.Width(), t.Height(), -1, 0)
	finish()
	return append([]byte("\x1bc"), snapshot.Replay(st)...)
}

type rowReader struct {
	tab    *kcell.Table
	m      vt.RowMap
	row    []kcell.Cell
	text   []byte
	styles []msg.Style
	known  []bool
}

type cellRows interface {
	RowInto(dst []kcell.Cell, y int, tab *kcell.Table, m *vt.RowMap) bool
}

const maxReaderStyles = 4096

func (r *rowReader) style(id uint16) msg.Style {
	if int(id) >= len(r.styles) {
		n := r.tab.Styles()
		r.styles = slices.Grow(r.styles, n-len(r.styles))[:max(n, int(id)+1)]
		r.known = slices.Grow(r.known, n-len(r.known))[:len(r.styles)]
	}
	if !r.known[id] {
		r.styles[id] = styleOf(r.tab, r.tab.StyleOf(id))
		r.known[id] = true
	}
	return r.styles[id]
}

func screenOf(t vt.Terminal, r *rowReader) *state.Screen {
	w, h := t.Width(), t.Height()
	s := state.NewScreen(w, h)
	if r.tab == nil || r.tab.Full() || r.tab.Styles() > maxReaderStyles {
		r.tab = kcell.NewTable()
		r.styles, r.known = r.styles[:0], r.known[:0]
	}
	r.row = slices.Grow(r.row[:0], w)[:w]
	src, _ := t.(cellRows)
	for y := range h {
		var line state.Line
		open, end := false, -1
		flush := func() {
			if open {
				line[len(line)-1].Text = string(r.text)
				r.text = r.text[:0]
				open = false
			}
		}
		if src == nil || !src.RowInto(r.row, y, r.tab, &r.m) {
			s.Lines[y] = line
			continue
		}
		for x, c := range r.row {
			if c.Width == 0 {
				continue
			}
			st := r.style(c.Style)
			if c.Flags == 0 && c.Rune == ' ' && st == (msg.Style{}) {
				flush()
				continue
			}
			if !open || line[len(line)-1].Style != st || end != x {
				flush()
				line = append(line, state.Run{Col: x, Style: st})
				open = true
			}
			r.text = r.tab.AppendText(r.text, c)
			end = x + int(c.Width)
		}
		flush()
		s.Lines[y] = line
	}
	pos := t.CursorPosition()
	s.Cursor = state.Cursor{X: min(max(pos.X, 0), w-1), Y: min(max(pos.Y, 0), h-1), Hidden: t.IsCursorHidden()}
	if t.CursorStyleSet() {
		shape, steady := t.CursorStyle()
		s.Cursor.Shape = int(shape) + 1
		s.Cursor.Blink = !steady
	}
	s.Title = t.Titles().Title
	return s
}

func styleOf(tab *kcell.Table, cs kcell.Style) msg.Style {
	st := msg.Style{Fg: colourOf(cs.Fg), Bg: colourOf(cs.Bg), UnderlineColor: colourOf(cs.Ul)}
	if cs.Link != 0 {
		st.Link = tab.LinkOf(cs.Link).URI
	}
	for _, m := range [...]struct {
		from kcell.Attr
		to   uint32
	}{
		{kcell.Bold, state.Bold}, {kcell.Faint, state.Faint}, {kcell.Italic, state.Italic},
		{kcell.Blink, state.Blink}, {kcell.RapidBlink, state.Blink}, {kcell.Reverse, state.Reverse},
		{kcell.Conceal, state.Hidden}, {kcell.Strikethrough, state.Strike},
	} {
		if cs.Attrs&m.from != 0 {
			st.Attrs |= m.to
		}
	}
	if cs.Underline != 0 {
		st.Attrs |= state.Underline
	}
	return st
}

func colourOf(c kcell.Color) uint32 {
	v := uint32(c)
	switch v >> 24 {
	case 1, 2:
		return state.Indexed | v&0xff
	case 3:
		return state.RGB | v&0xffffff
	}
	return 0
}
