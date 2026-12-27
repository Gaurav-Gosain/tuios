package session

import (
	"bytes"
	"testing"
	"time"
)

type stoppedPasteWriter struct {
	paneIO
	entered, release chan struct{}
	got              bytes.Buffer
}

func (w *stoppedPasteWriter) Write(b []byte) (int, error) {
	if w.got.Len() == 0 {
		close(w.entered)
		<-w.release
	}
	return w.got.Write(b)
}

func TestPasteWriterDrainsAfterStreamClose(t *testing.T) {
	const chunk = 32 << 10
	out := &stoppedPasteWriter{entered: make(chan struct{}), release: make(chan struct{})}
	ps := &paneStream{d: &Daemon{}, cs: &connState{}, sess: &Session{state: &SessionState{}}, pty: &PTY{pty: out}}
	done := make(chan struct{})
	go func() { defer close(done); ps.writeInput() }()
	var want bytes.Buffer
	for i := range 8 {
		data := bytes.Repeat([]byte{byte('A' + i)}, chunk)
		want.Write(data)
		if _, _, _, ok := ps.in.push(-1, data); !ok {
			t.Fatal("refused frame", i)
		}
		if i == 0 {
			select {
			case <-out.entered:
			case <-time.After(3 * time.Second):
				t.Fatal("the writer did not start")
			}
		}
	}
	ps.close()
	ps.close()
	ps.in.mu.Lock()
	n, queued := ps.in.bytes, len(ps.in.frames)
	ps.in.mu.Unlock()
	close(out.release)
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("the writer did not stop")
	}
	t.Logf("at close outstanding=%d queued=%d, delivered=%d outstanding=%d", n, queued, out.got.Len(), ps.in.bytes)
	if n != want.Len() || queued != 7 || !bytes.Equal(out.got.Bytes(), want.Bytes()) || ps.in.bytes != 0 {
		t.Fatal("the pane did not receive the whole paste exactly once")
	}
}
