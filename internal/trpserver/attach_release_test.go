package trpserver

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net"
	"testing"

	tuiosession "github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/trplink"
)

func TestBufferedOutputAfterDetachReleasesMemory(t *testing.T) {
	var buf bytes.Buffer
	if err := tuiosession.WritePTYOutput(&buf, "12345678-1234-1234-1234-123456789012", []byte("last line")); err != nil {
		t.Fatal(err)
	}
	local, remote := net.Pipe()
	defer remote.Close()
	q := newQuota(Limits{}.withDefaults())
	if !q.takeAttach() {
		t.Fatal("Cannot start the attach.")
	}
	a := limitAttachment(q.memory)
	a.cs.q = q
	a.ctx, a.end = context.WithCancel(t.Context())
	a.daemon = &daemonConn{conn: local, br: bufio.NewReader(&buf)}
	a.out = trplink.NewSharedOutbox(AttachBacklog, q.memory)
	a.close(io.EOF)
	a.readDaemon()
	if used := q.memory.Used(); used != 0 {
		t.Fatalf("The closed attach still reserves %d bytes for the last output.", used)
	}
}
