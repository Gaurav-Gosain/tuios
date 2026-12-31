package tuie2e

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/Gaurav-Gosain/tuios/internal/testcast"
	"github.com/Gaurav-Gosain/tuitest"
)

const castDir = "/tmp/tuios-e2e-casts"

type castTee struct {
	rec  *testcast.Recorder
	log  io.Writer
	out  io.Writer
	term atomic.Pointer[tuitest.Terminal]

	mu           sync.Mutex
	pending      []pendingChunk
	mirrored     int64
	framePending bool
}

type pendingChunk struct {
	p  []byte
	at time.Time
}

const inputAge = 50 * time.Millisecond

const maxPending = 256

func newCastTee(cols, rows int, log, out io.Writer) *castTee {
	c := &castTee{log: log, out: out}
	c.rec = testcast.New(cols, rows, testcast.Keyframes(c.keyframe))
	return c
}

func (c *castTee) keyframe() string {
	term := c.term.Load()
	if term == nil {
		c.framePending = true
		return ""
	}
	processed, _ := term.Progress()
	c.framePending = processed != c.mirrored || term.TermState().Mode(2026)
	if c.framePending {
		return ""
	}
	return screenANSI(term.Screen())
}

func (c *castTee) finishKeyframe() {
	if c.framePending {
		if frame := c.keyframe(); frame != "" {
			c.rec.Frame(frame)
		}
	}
}

func screenANSI(s tuitest.Screen) string {
	cols, rows := s.Size()
	var b strings.Builder
	b.WriteString("\x1b[0m\x1b[H\x1b[2J")
	for y := range rows {
		fmt.Fprintf(&b, "\x1b[%d;1H\x1b[0m", y+1)
		var pen string
		for x := 0; x < cols; x++ {
			c := s.Cell(x, y)
			if c.Width == 0 {
				continue
			}
			if sgr := cellSGR(c); sgr != pen {
				b.WriteString("\x1b[0")
				b.WriteString(sgr)
				b.WriteByte('m')
				pen = sgr
			}
			if c.Content == "" || c.Conceal {
				b.WriteByte(' ')
			} else {
				b.WriteString(c.Content)
			}
		}
	}
	b.WriteString("\x1b[0m")
	if x, y, visible := s.Cursor(); visible {
		fmt.Fprintf(&b, "\x1b[%d;%dH", y+1, x+1)
	}
	return b.String()
}

func cellSGR(c tuitest.Cell) string {
	var b strings.Builder
	for _, a := range []struct {
		on   bool
		code string
	}{{c.Bold, "1"}, {c.Faint, "2"}, {c.Italic, "3"}, {c.Underline, "4"}, {c.Blink, "5"}, {c.Reverse, "7"}, {c.Strikethrough, "9"}} {
		if a.on {
			b.WriteByte(';')
			b.WriteString(a.code)
		}
	}
	color := func(col tuitest.Color, base int) {
		switch col.Kind {
		case tuitest.ColorIndexed:
			fmt.Fprintf(&b, ";%d;5;%d", base, col.Index)
		case tuitest.ColorRGB:
			fmt.Fprintf(&b, ";%d;2;%d;%d;%d", base, col.R, col.G, col.B)
		}
	}
	color(c.Fg, 38)
	color(c.Bg, 48)
	return b.String()
}

type teeLog struct{ c *castTee }

func (w teeLog) Write(p []byte) (int, error) {
	c := w.c
	c.mu.Lock()
	if len(c.pending) >= maxPending {
		c.rec.Input(c.pending[0].p)
		c.pending = c.pending[1:]
	}
	c.pending = append(c.pending, pendingChunk{p, time.Now()})
	c.mu.Unlock()
	if c.log == nil {
		return len(p), nil
	}
	return c.log.Write(p)
}

type teeOut struct{ c *castTee }

func (w teeOut) Write(p []byte) (int, error) {
	c := w.c
	c.mu.Lock()
	match := -1
	for i, ch := range c.pending {
		if len(ch.p) == len(p) && unsafe.SliceData(ch.p) == unsafe.SliceData(p) {
			match = i
			break
		}
	}
	if match < 0 {
		match = len(c.pending)
	}
	for _, ch := range c.pending[:match] {
		c.rec.Input(ch.p)
	}
	c.pending = c.pending[min(match+1, len(c.pending)):]
	c.finishKeyframe()
	c.mirrored += int64(len(p))
	c.rec.Output(p)
	c.mu.Unlock()
	if c.out == nil {
		return len(p), nil
	}
	return c.out.Write(p)
}

func (c *castTee) flush(all bool) {
	c.mu.Lock()
	c.finishKeyframe()
	defer c.mu.Unlock()
	n := 0
	for _, ch := range c.pending {
		if !all && time.Since(ch.at) < inputAge {
			break
		}
		c.rec.Input(ch.p)
		n++
	}
	c.pending = c.pending[n:]
}

func (c *castTee) options() []tuitest.Option {
	return []tuitest.Option{tuitest.WithLog(teeLog{c}), tuitest.WithOutputMirror(teeOut{c})}
}

type castClient struct {
	tee  *castTee
	term *tuitest.Terminal
	name string
}

func (c *castClient) syncSize() {
	c.tee.flush(false)
	cols, rows := c.term.Screen().Size()
	if rc, rr := c.tee.rec.Size(); rc != cols || rr != rows {
		c.tee.rec.Resize(cols, rows)
	}
}

var (
	castMu      sync.Mutex
	castClients = map[any][]*castClient{}
)

func recordCast(t testing.TB, tee *castTee, term *tuitest.Terminal) {
	tee.term.Store(term)
	castMu.Lock()
	c := &castClient{tee: tee, term: term, name: fmt.Sprintf("client%d", len(castClients[t])+1)}
	castClients[t] = append(castClients[t], c)
	castMu.Unlock()
	t.Cleanup(func() {
		t.Helper()
		castMu.Lock()
		delete(castClients, t)
		castMu.Unlock()
		if !t.Failed() {
			return
		}
		c.syncSize()
		c.tee.flush(true)
		if c.tee.rec.Failures() == 0 {
			c.tee.rec.Fail("the test failed here; the test log has the message")
		}
		dir := castDir
		if os.Getenv(testcast.DirEnv) != "" {
			dir = ""
		}
		testcast.Keep(t, c.tee.rec, dir, c.name)
	})
}

func castsOf(t any) []*castClient {
	castMu.Lock()
	defer castMu.Unlock()
	return castClients[t]
}

func castWait(t any, what string, timeout time.Duration) func(outcome, message string) {
	clients := castsOf(t)
	waits := make([]*testcast.Wait, len(clients))
	for i, c := range clients {
		c.syncSize()
		waits[i] = c.tee.rec.WaitStart(what, timeout)
	}
	return func(outcome, message string) {
		for i, c := range clients {
			c.syncSize()
			waits[i].End(outcome)
			if message != "" {
				c.tee.rec.Fail(message)
			}
		}
	}
}

func castKey(t any, term *tuitest.Terminal, k any) {
	for _, c := range castsOf(t) {
		if c.term != term {
			continue
		}
		c.syncSize()
		switch v := k.(type) {
		case tuitest.Key:
			c.tee.rec.Sent(testcast.InputNote{Action: "key", Key: fmt.Sprintf("%q", string(v))})
		case string:
			c.tee.rec.Sent(testcast.InputNote{Action: "type", Text: v})
		default:
			c.tee.rec.Sent(testcast.InputNote{Action: "key", Key: fmt.Sprint(v)})
		}
	}
}
