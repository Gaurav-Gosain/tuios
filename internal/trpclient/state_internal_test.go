package trpclient

import (
	"bytes"
	"context"
	"io"
	"sync"
	"testing"
	"time"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/session"
	"tuios.dev/trp/state"
	"tuios.dev/trp/transport"

	"github.com/Gaurav-Gosain/tuios/internal/trplink"
)

type pipeStream struct {
	transport.Stream
	r *io.PipeReader
}

func (s *pipeStream) Read(p []byte) (int, error) { return s.r.Read(p) }
func (s *pipeStream) Abort(uint64)               { _ = s.r.Close() }

// TestLateStateKeepsTheOutputStream: a screen state can reach the client
// after the output stream that follows it, since states come on datagrams and
// output on a stream of its own. A state at the offset the stream starts at
// must not end the stream, or no output of the pane shows again.
func TestLateStateKeepsTheOutputStream(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b := &bridge{c: &Client{ctx: ctx}, id: 1, out: trplink.NewOutbox(1 << 20), panes: map[string]*paneState{}, inputs: map[string]*inputLane{}, predictors: map[string]*predictor{}}
	b.cond = sync.NewCond(&b.mu)
	const pane, at = "p", uint64(100)
	scr := state.NewScreen(10, 2)
	full := state.Diff(trplink.PaneKey(b.id, pane), nil, 0, scr, at)
	b.applyState(pane, full)

	r, w := io.Pipe()
	defer w.Close()
	done := make(chan struct{})
	go func() {
		b.readPane(&pipeStream{r: r})
		close(done)
	}()
	fw := frame.NewWriter(w)
	hdr := session.PaneOutputHeader{Pane: pane, Seq: at, Replay: []byte("\x1bc")}
	if err := fw.WriteFrame(frame.TypePaneOutputHeader, hdr.Append(nil)); err != nil {
		t.Fatal(err)
	}
	waitPane(t, b, pane, "the replay in the stream header", func(p *paneState) bool { return p.shown == nil && p.recv == at })

	b.applyState(pane, full)
	if err := fw.WriteFrame(frame.TypePaneOutput, []byte("AFTER")); err != nil {
		t.Fatalf("the client stopped reading the output stream after a late state: %v", err)
	}
	waitPane(t, b, pane, "the output after the late state", func(p *paneState) bool {
		return p.recv == at+5 && bytes.Contains(p.buf, []byte("AFTER"))
	})
	select {
	case <-done:
		t.Fatal("the client ended the output stream after a late state")
	default:
	}
}

func waitPane(t *testing.T, b *bridge, pane, what string, ok func(*paneState) bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		b.mu.Lock()
		got := ok(b.pane(pane))
		b.mu.Unlock()
		if got {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s never came", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
