package trpclient

import (
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/session"
	"tuios.dev/trp/transport"

	"github.com/Gaurav-Gosain/tuios/internal/linkresume"
)

type commandPipe struct {
	transport.Stream
	conn net.Conn
}

func (s commandPipe) Read(p []byte) (int, error)  { return s.conn.Read(p) }
func (s commandPipe) Write(p []byte) (int, error) { return s.conn.Write(p) }
func (s commandPipe) Close() error                { return s.conn.Close() }

func TestCommandWritesBeforeAnswer(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	_ = b.SetDeadline(time.Now().Add(2 * time.Second))
	rc := linkresume.New(linkresume.Options{})
	defer rc.Fail(io.EOF)
	go rc.Attach(&commandStream{Stream: commandPipe{conn: a}, link: rc}, 0)
	go rc.Write([]byte("hello"))
	if n, err := linkresume.ReadAck(b); n != 0 || err != nil {
		t.Fatalf("ack %d: %v", n, err)
	}
	var buf [1]byte
	if _, err := io.ReadFull(b, buf[:]); err != nil {
		t.Fatalf("no data before the answer: %v", err)
	}
	reply := session.ErrorMsg{Code: session.CodeNotAllowed, Message: "refused"}
	if err := frame.NewWriter(b).WriteFrame(frame.TypeError, reply.Append(nil)); err != nil {
		t.Fatal(err)
	}
	if _, err := rc.Read(buf[:]); !errors.Is(err, ErrLinkRefused) {
		t.Fatalf("expected refusal, got %v", err)
	}
}
