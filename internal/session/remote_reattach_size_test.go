package session

import (
	"context"
	"io"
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
