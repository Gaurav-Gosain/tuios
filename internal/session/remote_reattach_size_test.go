package session

import (
	"context"
	"errors"
	"io"
	"sync/atomic"
	"testing"
	"time"
)

type resizeOnResumeFederation struct{ countingFederation }

func (*resizeOnResumeFederation) OpenConnection(context.Context, string) (io.ReadWriteCloser, error) {
	return &scriptedStream{reply: `{"id":1,"result":{"pane":"12345678","resumed":true,"gap":true}}` + "\n"}, nil
}

func TestRemoteReattachKeepsLatestSize(t *testing.T) {
	p := &remotePane{
		id: "12345678", width: 80, height: 24, grace: time.Second,
		fed: &resizeOnResumeFederation{}, stream: &scriptedStream{},
		link: remotePaneLinkReconnecting, sending: true,
	}
	p.onLinkChange = func() {
		if err := p.SetWinsize(120, 40, 960, 640); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.reconnect(io.EOF); err != nil {
		t.Fatal(err)
	}
	if len(p.out) != 1 {
		t.Fatalf("Expected one size update, got %d", len(p.out))
	}
	got := p.out[0]
	if got.width != 120 || got.height != 40 || got.xpixel != 960 || got.ypixel != 640 || !got.nudge {
		t.Fatalf("Expected the latest size and a redraw after the gap, got %+v", got)
	}
}

type downFederation struct {
	resizeOnResumeFederation
	up    atomic.Bool
	tries atomic.Int32
	wants atomic.Int32
}

func (f *downFederation) Want(string) { f.wants.Add(1) }

func (f *downFederation) OpenConnection(ctx context.Context, host string) (io.ReadWriteCloser, error) {
	f.tries.Add(1)
	if !f.up.Load() {
		return nil, errors.New("the link is down")
	}
	return f.resizeOnResumeFederation.OpenConnection(ctx, host)
}

// TestAPaneAttachesAgainWhenItsLinkIsUp covers a pane on a machine whose link
// was down for a while. It must attach again when the link is up, and not at
// the end of the pause between two tries, which is 2 seconds here and grows.
func TestAPaneAttachesAgainWhenItsLinkIsUp(t *testing.T) {
	fed := &downFederation{}
	p := &remotePane{
		id: "12345678", host: "build", grace: time.Minute, done: make(chan struct{}),
		fed: fed, stream: &scriptedStream{}, sending: true,
	}
	s := &Session{ptys: map[string]*PTY{"p": {pty: p}}}
	back := make(chan error, 1)
	go func() { back <- p.reconnect(io.EOF) }()
	pollUntil(t, 20*time.Second, "four tries fail", func() bool { return fed.tries.Load() >= 4 })
	if fed.wants.Load() < 4 {
		t.Error("the pane did not say that it waits for its machine")
	}
	s.WakeWaitingPanes("other")
	fed.up.Store(true)
	s.WakeWaitingPanes("build")
	select {
	case err := <-back:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("the pane did not attach again when its link came up")
	}
}
