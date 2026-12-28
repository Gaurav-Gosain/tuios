package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type lifeLink struct {
	t       *testing.T
	b       *backend
	start   time.Time
	gate    chan struct{}
	mu      sync.Mutex
	streams []*lifeWire
}

type lifeWire struct {
	owner *dc.PaneStream
	mu    sync.Mutex
	sites []string
	net.Conn
	peer                             net.Conn
	closes, eof, reading, frameReads atomic.Int32
	replies                          int
	replied                          bool
	route                            [2]string
	fit                              [2]int
	input                            []byte
	leases                           [][2]int
	at                               []time.Duration
}

func (w *lifeWire) Read(b []byte) (int, error) {
	if w.replies >= 2 {
		w.frameReads.Add(1)
		w.reading.Add(1)
		defer w.reading.Add(-1)
	}
	n, err := w.Conn.Read(b)
	if w.replies < 2 && n > 0 && b[n-1] == '\n' {
		w.replies++
	}
	return n, err
}

func (w *lifeWire) Close() error {
	_, file, line, _ := runtime.Caller(2)
	w.mu.Lock()
	w.sites = append(w.sites, fmt.Sprintf("%s:%d", filepath.Base(file), line))
	w.closes.Add(1)
	w.mu.Unlock()
	return w.Conn.Close()
}

func (l *lifeLink) Status() dc.TransportStatus { return dc.TransportStatus{State: dc.TransportUp} }
func (l *lifeLink) Caps() dc.Caps              { return dc.CapRemote | dc.CapHuman }
func (l *lifeLink) Close() error               { return nil }

func (l *lifeLink) Open(ctx context.Context, _ dc.OpenOptions) (net.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	client, peer := net.Pipe()
	w := &lifeWire{Conn: client, peer: peer}
	go l.serve(w)
	return w, nil
}

func (l *lifeLink) serve(w *lifeWire) {
	defer w.peer.Close()
	in := bufio.NewReader(w.peer)
	out := json.NewEncoder(w.peer)
	for {
		var req struct {
			ID     json.RawMessage
			Verb   string
			Params struct {
				Session, Window string
				Cols            int `json:"lease_cols"`
				Rows            int `json:"lease_rows"`
			}
		}
		line, err := in.ReadBytes('\n')
		if err != nil {
			return
		}
		if err = json.Unmarshal(line, &req); err != nil {
			l.t.Error(err)
			return
		}
		res := map[string]any{}
		switch req.Verb {
		case "hello":
			res["protocol"] = dc.VerbProtocolVersion
		case "trp-pin":
		case "stream-pane":
			w.route = [2]string{req.Params.Session, req.Params.Window}
			w.fit = [2]int{req.Params.Cols, req.Params.Rows}
			l.mu.Lock()
			l.streams = append(l.streams, w)
			first := len(l.streams) == 1
			l.mu.Unlock()
			if first && l.gate != nil {
				<-l.gate
			}
			res["cols"], res["rows"] = 80, 24
		default:
			l.t.Errorf("unexpected verb %q", req.Verb)
			return
		}
		if err := out.Encode(map[string]any{"id": req.ID, "result": res}); err != nil {
			return
		}
		if req.Verb == "stream-pane" {
			w.mu.Lock()
			w.replied = true
			w.mu.Unlock()
			break
		}
	}
	for {
		var head [5]byte
		if _, err := io.ReadFull(in, head[:]); err != nil {
			if err == io.EOF {
				w.eof.Add(1)
			} else if err != io.ErrClosedPipe {
				l.t.Error(err)
			}
			return
		}
		data := make([]byte, binary.BigEndian.Uint32(head[1:]))
		if _, err := io.ReadFull(in, data); err != nil {
			l.t.Error(err)
			return
		}
		switch head[0] {
		case dc.PaneFrameInput:
			w.mu.Lock()
			w.input = append(w.input, data...)
			w.mu.Unlock()
		case dc.PaneFrameLease:
			if len(data) != 4 {
				l.t.Errorf("lease length %d", len(data))
				return
			}
			w.mu.Lock()
			w.leases = append(w.leases, [2]int{int(binary.BigEndian.Uint16(data)), int(binary.BigEndian.Uint16(data[2:]))})
			w.at = append(w.at, time.Since(l.start))
			w.mu.Unlock()
		case dc.PaneFrameActivity, dc.PaneFrameViewer:
		default:
			l.t.Errorf("unexpected frame %q", head[0])
		}
	}
}

func newLifeLink(t *testing.T, gate chan struct{}) *lifeLink {
	b := &backend{changed: func() {}}
	l := &lifeLink{b: b, t: t, start: time.Now(), gate: gate}
	c := b.newConn(saved{Name: "m"})
	c.t, c.r = l, dc.NewRemote(l, "test")
	b.conns = []*conn{c}
	return l
}

func (l *lifeLink) open() *livePane {
	p := l.b.OpenPane("m", "s", "w", func() {}).(*livePane)
	p.Fit(80, 24)
	synctest.Wait()
	return p
}

func (l *lifeLink) wire(n int) *lifeWire {
	l.t.Helper()
	synctest.Wait()
	if len(l.streams) != n {
		l.t.Fatalf("opened %d streams, want %d", len(l.streams), n)
	}
	w := l.streams[n-1]
	if w.route != [2]string{"s", "w"} || w.fit != [2]int{80, 24} {
		l.t.Fatalf("route %q fit %v", w.route, w.fit)
	}
	return w
}

func (l *lifeLink) receipt(stage string, p *livePane, w *lifeWire) {
	l.t.Helper()
	synctest.Wait()
	l.b.mu.Lock()
	defer l.b.mu.Unlock()
	p.mu.Lock()
	defer p.mu.Unlock()
	w.mu.Lock()
	defer w.mu.Unlock()
	_, registered := l.b.panes[p]
	if w.owner == nil && w.replied {
		w.owner = p.ps
	}
	published := w.owner != nil && w.owner == p.ps
	l.t.Logf("%v %s route=%v fit=%v panes=%d registered=%t reply=%t published=%t reads=%d active=%d close=%d peerEOF=%d leases=%v at=%v input=%q held=%q late=%q sites=%v", time.Since(l.start), stage, w.route, w.fit, len(l.b.panes), registered, w.replied, published, w.frameReads.Load(), w.reading.Load(), w.closes.Load(), w.eof.Load(), w.leases, w.at, w.input, p.held, p.late, w.sites)
}

func (w *lifeWire) checkClosed(t *testing.T) {
	t.Helper()
	if w.closes.Load() != 1 {
		t.Errorf("Close calls=%d, want 1", w.closes.Load())
	}
	if w.eof.Load() != 1 {
		t.Errorf("peer EOF=%d, want 1", w.eof.Load())
	}
	if w.reading.Load() != 0 {
		t.Errorf("active readers=%d, want 0", w.reading.Load())
	}
}

func (l *lifeLink) finish() {
	if l.gate != nil {
		select {
		case <-l.gate:
		default:
			close(l.gate)
		}
	}
	synctest.Wait()
	for p := range l.b.panes {
		p.Close()
	}
	synctest.Wait()
	for _, w := range l.streams {
		_ = w.peer.Close()
	}
	synctest.Wait()
	c := l.b.conns[0]
	if c.checker != nil {
		_ = c.checker.Close()
	}
	c.cancel()
	synctest.Wait()
}
