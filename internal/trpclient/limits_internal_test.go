package trpclient

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/session"
	"tuios.dev/trp/state"

	"github.com/Gaurav-Gosain/tuios/internal/trplink"
	"tuios.dev/vt"
)

func openPane(t *testing.T, b *bridge, hdr session.PaneOutputHeader) (*frame.Writer, <-chan struct{}) {
	t.Helper()
	r, w := io.Pipe()
	done := make(chan struct{})
	go func() {
		b.readPane(&pipeStream{r: r})
		close(done)
	}()
	t.Cleanup(func() { _ = w.Close() })
	fw := frame.NewWriter(w)
	if err := fw.WriteFrame(frame.TypePaneOutputHeader, hdr.Append(nil)); err != nil {
		t.Fatal(err)
	}
	return fw, done
}

func setImageWait(t *testing.T, d time.Duration) {
	old := imageWait
	imageWait = d
	t.Cleanup(func() { imageWait = old })
}

// TestAMissingImageDoesNotStopThePane: a server names an image and never
// sends it. The pane waits for the image for a while and then goes on without
// it. An image that is still on its way keeps the pane waiting.
func TestAMissingImageDoesNotStopThePane(t *testing.T) {
	const pane = "p"
	setImageWait(t, 100*time.Millisecond)
	b, got := pumpBridge(t)
	b.c.images.begin()
	b.mu.Lock()
	b.pane(pane).inserts = []imageInsert{{at: 0, hash: "none", keys: "a=T"}}
	b.mu.Unlock()
	addOutput(b, pane, "after")
	select {
	case m := <-got:
		t.Fatalf("the app got message type %d while the image was on its way", m.Type)
	case <-time.After(400 * time.Millisecond):
	}
	b.c.images.end()
	wantOutput(t, got, "after")
}

// TestImageRefsOfAPaneAreBounded: image refs whose images do not come fill
// the list of the pane up to its limit, and then the stream waits. The refs
// go on when the pane catches up.
func TestImageRefsOfAPaneAreBounded(t *testing.T) {
	const pane = "p"
	b, _ := pumpBridge(t)
	fw, _ := openPane(t, b, session.PaneOutputHeader{Pane: pane})
	sent := make(chan struct{})
	go func() {
		defer close(sent)
		for i := range maxPaneInserts + 2000 {
			ref := session.ImageRef{Pane: pane, Hash: fmt.Appendf(nil, "image-%d", i), Keys: "a=T"}
			if fw.WriteFrame(frame.TypeImageRef, ref.Append(nil)) != nil {
				return
			}
		}
	}()
	waitPane(t, b, pane, "a full list of refs", func(p *paneState) bool { return len(p.inserts) >= maxPaneInserts })
	select {
	case <-sent:
		t.Error("the stream did not wait at a full list of refs")
	case <-time.After(200 * time.Millisecond):
	}
	b.mu.Lock()
	n := len(b.pane(pane).inserts)
	b.pane(pane).inserts = b.pane(pane).inserts[n-1:]
	b.cond.Broadcast()
	b.mu.Unlock()
	if n > maxPaneInserts {
		t.Errorf("the pane holds %d refs, want at most %d", n, maxPaneInserts)
	}
	select {
	case <-sent:
	case <-time.After(5 * time.Second):
		t.Fatal("the stream did not go on after the list had room")
	}
}

// TestANewStreamEndsAWaitForRefs: a stream that waits at a full list of refs
// ends when the server opens a new output stream of the pane.
func TestANewStreamEndsAWaitForRefs(t *testing.T) {
	const pane = "p"
	b, _ := pumpBridge(t)
	b.mu.Lock()
	b.pane(pane).inserts = make([]imageInsert, maxPaneInserts)
	b.mu.Unlock()
	old, done := openPane(t, b, session.PaneOutputHeader{Pane: pane})
	ref := session.ImageRef{Pane: pane, Hash: []byte("more"), Keys: "a=T"}
	if err := old.WriteFrame(frame.TypeImageRef, ref.Append(nil)); err != nil {
		t.Fatal(err)
	}
	go func() { _ = old.WriteFrame(frame.TypePaneOutput, []byte("x")) }()
	time.Sleep(50 * time.Millisecond)
	openPane(t, b, session.PaneOutputHeader{Pane: pane, Seq: 10})
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the old stream still waits after the new one opened")
	}
}

// TestPaneListsAreBounded: marks, early screens and jumps that a server sends
// again and again stop at their limits.
func TestPaneListsAreBounded(t *testing.T) {
	setMarkWait(t, time.Minute)
	b := newTestBridge(t)
	b.mu.Lock()
	p := b.pane("p")
	for i := range uint64(3 * maxPaneMarks) {
		b.addMarkLocked("p", p, i+1)
		b.screenAtLocked("q", b.pane("q"), i+1)
	}
	if n := len(p.marks); n > maxPaneMarks {
		t.Errorf("the pane holds %d marks, want at most %d", n, maxPaneMarks)
	}
	if n := len(b.pane("q").early); n > maxPaneMarks {
		t.Errorf("the pane holds %d early screens, want at most %d", n, maxPaneMarks)
	}
	b.mu.Unlock()
	b.mu.Lock()
	b.pane("j").jumps = make([]jump, maxPaneJumps-2, maxPaneJumps)
	b.mu.Unlock()
	for i := range uint64(10) {
		fw, _ := openPane(t, b, session.PaneOutputHeader{Pane: "j", Seq: 10 * (i + 1)})
		_ = fw.WriteFrame(frame.TypePaneOutput, []byte("x"))
		waitPane(t, b, "j", "the output after a gap", func(p *paneState) bool { return p.recv == 10*(i+1)+1 })
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if n := len(b.pane("j").jumps); n > maxPaneJumps {
		t.Errorf("the pane holds %d gaps, want at most %d", n, maxPaneJumps)
	}
}

// TestPendingPaintIsBounded: replays and screen states that come faster than
// the app reads them do not add up. The paint that waits still draws the last
// screen.
func TestPendingPaintIsBounded(t *testing.T) {
	const pane = "p"
	b := newTestBridge(t)
	replay := append([]byte("\x1bc"), bytes.Repeat([]byte("r"), 300<<10)...)
	for i := range uint64(20) {
		openPane(t, b, session.PaneOutputHeader{Pane: pane, Seq: i + 1, Replay: replay})
		waitPane(t, b, pane, "the replay", func(p *paneState) bool { return p.recv == i+1 })
	}
	b.mu.Lock()
	n := len(b.pane(pane).paint)
	b.mu.Unlock()
	if n > maxPaint {
		t.Errorf("%d bytes of replays wait for the app, want at most %d", n, maxPaint)
	}

	var prev *state.Screen
	const cols, rows = 200, 100
	seq := uint64(100)
	for i := range 300 {
		scr := state.NewScreen(cols, rows)
		for y := range scr.Lines {
			scr.Lines[y] = state.Line{{Text: strings.Repeat(string(rune('a'+(i*7+y*y)%26)), cols)}}
		}
		base := seq
		if prev == nil {
			base = 0
		}
		seq++
		b.applyState(pane, state.Diff(trplink.PaneKey(b.id, pane), prev, base, scr, seq))
		prev = scr
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	p := b.pane(pane)
	if p.shownSeq != seq {
		t.Fatalf("the client shows the state at %d, want %d", p.shownSeq, seq)
	}
	if n := len(p.paint); n > maxPaint {
		t.Errorf("%d bytes of screens wait for the app, want at most %d", n, maxPaint)
	}
	if !bytes.HasPrefix(p.paint, []byte("\x1bc")) {
		t.Error("the replay before the screens is gone")
	}
	got, want := vt.NewWithScrollback(cols, rows, 1), vt.NewWithScrollback(cols, rows, 1)
	_, _ = got.Write(p.paint)
	_, _ = want.Write(state.Repaint(nil, prev))
	if got.String() != want.String() {
		t.Error("the paint does not draw the last screen")
	}
}

// TestLooseImagesStayForTheirPane: a client whose cache is full still keeps
// the last images past it, so an image does not go before its pane draws it.
func TestLooseImagesStayForTheirPane(t *testing.T) {
	ic := &imageCache{size: ImageCache}
	const n = 20
	hash := func(i int) string { h := sha256.Sum256([]byte{byte(i)}); return string(h[:]) }
	for i := range n {
		if ic.add(hash(i), make([]byte, 8<<20)) {
			t.Fatal("a full cache kept an image")
		}
	}
	held := 0
	for i := range n {
		if _, ok := ic.get(hash(i)); ok {
			held++
		} else if i >= n-ImageLoose/(8<<20) {
			t.Errorf("image %d of %d is gone", i, n)
		}
	}
	if held != ImageLoose/(8<<20) {
		t.Errorf("a full cache holds %d more images of 8 MiB, want %d", held, ImageLoose/(8<<20))
	}
}

func newTestBridge(t *testing.T) *bridge {
	t.Helper()
	b := &bridge{c: &Client{ctx: t.Context(), opts: Options{Logf: func(string, ...any) {}}}, id: 1, out: trplink.NewOutbox(1 << 20), panes: map[string]*paneState{}, inputs: map[string]*inputLane{}, predictors: map[string]*predictor{}}
	b.cond = sync.NewCond(&b.mu)
	return b
}
