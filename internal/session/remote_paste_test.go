package session

import (
	"bufio"
	"bytes"
	"errors"
	"testing"
)

func TestBusyRemotePasteLeavesNoPrefix(t *testing.T) {
	rp := &remotePane{br: bufio.NewReader(bytes.NewReader(nil)), sending: true}
	p := &PTY{pty: rp}
	data := bytes.Repeat([]byte("x"), largeFrame+1)
	rp.outBytes = remotePaneOutMax - largeFrame
	if n, err := p.Write(data); n != 0 || !errors.Is(err, errPaneInputBusy) {
		t.Fatalf("Busy write accepted %d bytes, error %v", n, err)
	}
	if len(rp.out) != 0 || rp.outBytes != remotePaneOutMax-largeFrame {
		t.Fatal("The refused paste changed the queue.")
	}
	rp.outBytes = 0
	if n, err := p.Write(data); n != len(data) || err != nil {
		t.Fatalf("Retry accepted %d bytes, error %v", n, err)
	}
	if len(rp.out) != 1 || !bytes.Equal(rp.out[0].data, data) {
		t.Fatal("The retry must queue the paste once.")
	}
}
