package trpclient

import (
	"bytes"
	"strconv"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"tuios.dev/vt"
	"tuios.dev/vt/snapshot"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	tuiosession "github.com/Gaurav-Gosain/tuios/internal/session"
)

// Predict sets predictive echo: the client draws typed text before the
// server echoes it, underlined until the echo comes.
type Predict int

const (
	// PredictOff draws only what the server sends.
	PredictOff Predict = iota
	// PredictOn draws predictions while the round trip is long enough to
	// notice: above 30 ms, until it drops below 20 ms.
	PredictOn
	// PredictAlways draws predictions on any link.
	PredictAlways
)

// ParsePredict reads the value of the --predict flag.
func ParsePredict(s string) (Predict, error) {
	switch s {
	case "", "off":
		return PredictOff, nil
	case "on":
		return PredictOn, nil
	case "always":
		return PredictAlways, nil
	}
	return PredictOff, errfmt.Errorf("--predict takes off, on or always, not %q", s)
}

const (
	predictShowRTT = 30 * time.Millisecond
	predictHideRTT = 20 * time.Millisecond
	predictTick    = 50 * time.Millisecond
	maxPredictions = 256
)

type prediction struct {
	x, y  int
	ch    string
	seq   uint64
	acked time.Time
}

type predictor struct {
	mu        sync.Mutex
	term      vt.Terminal
	preds     []prediction
	px, py    int
	confirmed bool
	shown     bool
	acked     uint64
	control   uint64
}

func (b *bridge) showPredictions() bool {
	switch b.c.opts.Predict {
	case PredictAlways:
		return true
	case PredictOn:
		b.mu.Lock()
		conn := b.conn
		b.mu.Unlock()
		if conn == nil {
			return false
		}
		rtt := conn.RTTStats().Smoothed
		b.predMu.Lock()
		defer b.predMu.Unlock()
		b.predictLatch = rtt >= predictShowRTT || (b.predictLatch && rtt >= predictHideRTT)
		return b.predictLatch
	}
	return false
}

func (b *bridge) predictorFor(name string) *predictor {
	if b.c.opts.Predict == PredictOff {
		return nil
	}
	b.predMu.Lock()
	defer b.predMu.Unlock()
	pr := b.predictors[name]
	if pr == nil {
		pr = &predictor{}
		b.predictors[name] = pr
	}
	return pr
}

func (b *bridge) writePane(name string, data []byte) error {
	pr := b.predictorFor(name)
	if pr == nil {
		return b.writeRemote(func() error { return tuiosession.WritePTYOutput(b.remote, name, data) })
	}
	pr.mu.Lock()
	defer pr.mu.Unlock()
	out := pr.restore(nil)
	out = append(out, data...)
	if pr.term != nil {
		_, _ = pr.term.Write(data)
		_ = pr.term.TakeResponses()
	}
	out = pr.settle(out, b.acked(name), b.grace(), b.showPredictions())
	return b.writeRemote(func() error { return tuiosession.WritePTYOutput(b.remote, name, out) })
}

func (b *bridge) writeImage(name, keys string, data []byte) error {
	pr := b.predictorFor(name)
	if pr == nil {
		return b.writeRemote(func() error { return writeImage(b.remote, name, keys, data) })
	}
	pr.mu.Lock()
	defer pr.mu.Unlock()
	pre := pr.restore(nil)
	if pr.term != nil {
		if cmd, err := vt.ParseKittyHeader([]byte(keys)); err == nil {
			if r, ok := pr.term.(interface{ ReserveKittyPlacement(*vt.KittyCommand) }); ok {
				r.ReserveKittyPlacement(cmd)
			}
		}
	}
	return b.writeRemote(func() error {
		if len(pre) > 0 {
			if err := tuiosession.WritePTYOutput(b.remote, name, pre); err != nil {
				return err
			}
		}
		return writeImage(b.remote, name, keys, data)
	})
}

func (b *bridge) writeMessage(pane string, data []byte) error {
	var pr *predictor
	if pane != "" {
		pr = b.predictorFor(pane)
	}
	if pr == nil {
		return b.writeRemote(func() error { _, err := b.remote.Write(data); return err })
	}
	pr.mu.Lock()
	defer pr.mu.Unlock()
	var pre []byte
	if m, err := tuiosession.ReadMessage(bytes.NewReader(data)); err == nil {
		switch m.Type {
		case tuiosession.MsgPTYResized:
			var p tuiosession.PTYResizedPayload
			if m.ParsePayload(&p) == nil && p.Width > 0 && p.Height > 0 {
				pre = pr.clear(pre)
				if pr.term == nil {
					pr.term = newPredictTerm(p.Width, p.Height)
				} else {
					pr.term.Resize(p.Width, p.Height)
				}
			}
		case tuiosession.MsgTerminalState, tuiosession.MsgPTYFrame:
			var p tuiosession.TerminalStatePayload
			if m.ParsePayload(&p) == nil && p.State != nil && p.State.Width > 0 && p.State.Height > 0 {
				pre = pr.clear(pre)
				pr.term = newPredictTerm(p.State.Width, p.State.Height)
				if snapshot.Apply(pr.term, p.State) != nil {
					pr.term = nil
				}
			}
		case tuiosession.MsgPTYClosed:
			pre = pr.clear(pre)
			pr.term = nil
		}
	}
	return b.writeRemote(func() error {
		if len(pre) > 0 {
			if err := tuiosession.WritePTYOutput(b.remote, pane, pre); err != nil {
				return err
			}
		}
		_, err := b.remote.Write(data)
		return err
	})
}

func (b *bridge) writeRemote(fn func() error) error {
	b.wmu.Lock()
	defer b.wmu.Unlock()
	return fn()
}

func (b *bridge) acked(name string) uint64 {
	b.mu.Lock()
	lane := b.inputs[name]
	b.mu.Unlock()
	if lane == nil {
		return 0
	}
	return lane.log.Acked()
}

func (b *bridge) grace() time.Duration {
	b.mu.Lock()
	conn := b.conn
	b.mu.Unlock()
	g := 100 * time.Millisecond
	if conn != nil {
		g = max(g, conn.RTTStats().Smoothed)
	}
	return g
}

func (b *bridge) typed(name string, data []byte, seq uint64) {
	pr := b.predictorFor(name)
	if pr == nil {
		return
	}
	show := b.showPredictions()
	pr.mu.Lock()
	defer pr.mu.Unlock()
	pr.acked = b.acked(name)
	out := pr.predict(data, seq, show)
	if len(out) > 0 {
		_ = b.writeRemote(func() error { return tuiosession.WritePTYOutput(b.remote, name, out) })
	}
	b.tickPredictions()
}

func (b *bridge) tickPredictions() {
	b.predMu.Lock()
	defer b.predMu.Unlock()
	if b.predictTicking {
		return
	}
	b.predictTicking = true
	time.AfterFunc(predictTick, b.checkPredictions)
}

func (b *bridge) checkPredictions() {
	b.predMu.Lock()
	b.predictTicking = false
	names := make([]string, 0, len(b.predictors))
	for name := range b.predictors {
		names = append(names, name)
	}
	b.predMu.Unlock()
	b.mu.Lock()
	ended := b.ended
	b.mu.Unlock()
	if ended {
		return
	}
	open := false
	show := b.showPredictions()
	for _, name := range names {
		pr := b.predictorFor(name)
		pr.mu.Lock()
		if len(pr.preds) > 0 {
			before := pr.shown
			out := pr.settle(pr.restore(nil), b.acked(name), b.grace(), show)
			if len(out) > 0 && (before || pr.shown) {
				_ = b.writeRemote(func() error { return tuiosession.WritePTYOutput(b.remote, name, out) })
			}
			open = open || len(pr.preds) > 0
		}
		pr.mu.Unlock()
	}
	if open {
		b.tickPredictions()
	}
}

func (pr *predictor) predict(data []byte, seq uint64, show bool) []byte {
	if pr.term == nil {
		return nil
	}
	if len(data) == 1 && (data[0] == 0x7f || data[0] == 0x08) {
		if n := len(pr.preds); n > 0 && pr.preds[n-1].x == pr.px-1 && pr.preds[n-1].y == pr.py {
			out := pr.restore(nil)
			pr.preds = pr.preds[:n-1]
			pr.px--
			return pr.draw(out, show)
		}
		return pr.clear(nil)
	}
	if !printable(data) {
		out := pr.clear(nil)
		pr.confirmed = false
		pr.control = seq
		return out
	}
	if pr.control > pr.acked {
		return nil
	}
	if len(pr.preds) == 0 {
		pos := pr.term.CursorPosition()
		pr.px, pr.py = pos.X, pos.Y
		if !pr.canPredict() {
			return nil
		}
	}
	w := pr.term.Width()
	for _, r := range string(data) {
		if pr.px >= w-1 || len(pr.preds) >= maxPredictions || !pr.blankFrom(pr.px) {
			out := pr.clear(nil)
			return out
		}
		pr.preds = append(pr.preds, prediction{x: pr.px, y: pr.py, ch: string(r), seq: seq})
		pr.px++
	}
	return pr.draw(pr.restore(nil), show)
}

func (pr *predictor) canPredict() bool {
	t := pr.term
	g, ok := t.(interface{ AtGround() bool })
	if !ok || !g.AtGround() || t.CursorPendingWrap() {
		return false
	}
	pen, link := t.CursorPen()
	if !pen.IsZero() || link.URL != "" {
		return false
	}
	return !t.GetModes()[6]
}

func (pr *predictor) blankFrom(x int) bool {
	for ; x < pr.term.Width(); x++ {
		c := pr.term.CellAt(x, pr.py)
		if c != nil && c.Content != "" && c.Content != " " {
			return false
		}
	}
	return true
}

func printable(data []byte) bool {
	if len(data) == 0 || len(data) > 64 || !utf8.Valid(data) {
		return false
	}
	for _, r := range string(data) {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) || ansi.StringWidth(string(r)) != 1 {
			return false
		}
	}
	return true
}

func (pr *predictor) settle(out []byte, acked uint64, grace time.Duration, show bool) []byte {
	pr.acked = acked
	if pr.term == nil || len(pr.preds) == 0 {
		pr.preds = pr.preds[:0]
		return out
	}
	now := time.Now()
	keep := pr.preds[:0]
	wrong := false
	for _, p := range pr.preds {
		c := pr.term.CellAt(p.x, p.y)
		echoed := c != nil && c.Content == p.ch
		pr.confirmed = pr.confirmed || echoed && p.seq <= acked
		if echoed && pr.confirmed {
			continue
		}
		if !echoed && p.seq <= acked {
			if p.acked.IsZero() {
				p.acked = now
			} else if now.Sub(p.acked) > grace {
				wrong = true
			}
		}
		keep = append(keep, p)
	}
	pr.preds = keep
	if wrong || pr.term.CursorPosition().Y != pr.py {
		out = pr.clear(out)
		pr.confirmed = false
		return out
	}
	return pr.draw(out, show)
}

func (pr *predictor) draw(out []byte, show bool) []byte {
	if len(pr.preds) == 0 || !show || !pr.confirmed || !pr.canPredict() {
		return out
	}
	for _, p := range pr.preds {
		out = columnBytes(out, p.x)
		out = append(out, "\x1b[0;4m"...)
		out = append(out, p.ch...)
	}
	out = append(out, "\x1b[0m"...)
	out = columnBytes(out, pr.px)
	pr.shown = true
	return out
}

func (pr *predictor) restore(out []byte) []byte {
	if !pr.shown || pr.term == nil {
		pr.shown = false
		return out
	}
	pr.shown = false
	for _, p := range pr.preds {
		out = pr.paintCell(out, p.x, p.y)
	}
	pos := pr.term.CursorPosition()
	out = append(out, "\x1b[0m"...)
	return columnBytes(out, pos.X)
}

func (pr *predictor) clear(out []byte) []byte {
	out = pr.restore(out)
	pr.preds = pr.preds[:0]
	return out
}

func (pr *predictor) paintCell(out []byte, x, y int) []byte {
	c := pr.term.CellAt(x, y)
	out = columnBytes(out, x)
	if c == nil || c.Width == 0 {
		return append(out, "\x1b[0m "...)
	}
	out = append(out, c.Style.String()...)
	if c.Content == "" {
		return append(out, ' ')
	}
	return append(out, c.Content...)
}

func newPredictTerm(w, h int) vt.Terminal {
	t := vt.NewWithScrollback(w, h, 1)
	if d, ok := t.(interface{ DiscardScrollback() }); ok {
		d.DiscardScrollback()
	}
	return t
}

func columnBytes(b []byte, x int) []byte {
	b = append(b, "\x1b["...)
	b = strconv.AppendInt(b, int64(x+1), 10)
	return append(b, 'G')
}
