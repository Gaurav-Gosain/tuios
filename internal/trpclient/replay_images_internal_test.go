package trpclient

import (
	"context"
	"io"
	"sync"
	"testing"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/session"

	"github.com/Gaurav-Gosain/tuios/internal/trplink"
)

// TestReplayDropsTheOldStreamsImages: a server that resumes a pane from an
// image cut sends a new output stream whose header replays the screen at the
// cut, which starts with RIS. The image refs from the cut on come again on
// the new stream. The client must place exactly those: an insert the old
// stream queued is for a screen the replay wiped, and a count of refs the old
// stream gave at the cut offset must not make the client skip the new ref
// there. Before the fix the client kept both, so the GIF frame at the cut
// never showed and the cursor stayed above it, or an old frame was placed
// after the bytes that follow it, where the last frame ended.
func TestReplayDropsTheOldStreamsImages(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b := &bridge{c: &Client{ctx: ctx, opts: Options{Logf: func(string, ...any) {}}}, id: 1, out: trplink.NewOutbox(1 << 20), panes: map[string]*paneState{}, inputs: map[string]*inputLane{}, predictors: map[string]*predictor{}}
	b.cond = sync.NewCond(&b.mu)
	const pane, at = "p", uint64(100)

	stream := func(hdr session.PaneOutputHeader) (*frame.Writer, func()) {
		r, w := io.Pipe()
		done := make(chan struct{})
		go func() {
			b.readPane(&pipeStream{r: r})
			close(done)
		}()
		fw := frame.NewWriter(w)
		if err := fw.WriteFrame(frame.TypePaneOutputHeader, hdr.Append(nil)); err != nil {
			t.Fatal(err)
		}
		return fw, func() { _ = w.Close(); <-done }
	}
	ref := func(fw *frame.Writer, seq uint64, hash string) {
		t.Helper()
		r := session.ImageRef{Pane: pane, Seq: seq, Hash: []byte(hash), Keys: "a=T,f=32,c=16,r=6"}
		if err := fw.WriteFrame(frame.TypeImageRef, r.Append(nil)); err != nil {
			t.Fatal(err)
		}
	}
	out := func(fw *frame.Writer, data string) {
		t.Helper()
		if err := fw.WriteFrame(frame.TypePaneOutput, []byte(data)); err != nil {
			t.Fatal(err)
		}
	}

	old, end := stream(session.PaneOutputHeader{Pane: pane, Seq: at - 3})
	out(old, "\x1b[s")
	ref(old, at, "old-1")
	out(old, "\x1b[u")
	ref(old, at+3, "old-2")
	waitPane(t, b, pane, "the refs of the first stream", func(p *paneState) bool { return len(p.inserts) == 2 })
	end()

	cut, end := stream(session.PaneOutputHeader{Pane: pane, Seq: at, Replay: []byte("\x1bc")})
	defer end()
	ref(cut, at, "new-1")
	out(cut, "\x1b[u")
	ref(cut, at+3, "new-2")
	out(cut, "\r\n")
	waitPane(t, b, pane, "the output after the cut", func(p *paneState) bool { return p.recv == at+5 })

	b.mu.Lock()
	got := append([]imageInsert(nil), b.pane(pane).inserts...)
	b.mu.Unlock()
	want := []imageInsert{{at: at, hash: "new-1"}, {at: at + 3, hash: "new-2"}}
	if len(got) != len(want) {
		t.Fatalf("after the replay the client queued %+v, want the refs of the new stream %+v", got, want)
	}
	for i := range want {
		if got[i].at != want[i].at || got[i].hash != want[i].hash {
			t.Fatalf("after the replay the client queued %+v, want the refs of the new stream %+v", got, want)
		}
	}
}
