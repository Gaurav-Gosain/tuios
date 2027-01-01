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
	go rc.Attach(&openingStream{Stream: commandPipe{conn: a}, link: rc, once: true}, 0)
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

type cutWrites struct {
	commandPipe
	wrote chan struct{}
}

func (s cutWrites) Write(p []byte) (int, error) {
	select {
	case s.wrote <- struct{}{}:
	default:
	}
	return 0, io.ErrClosedPipe
}

// TestAnOpeningStreamTellsWhy: a stream of a host link sends before the server
// answers. When the server refuses it and takes no more bytes, the reader gets
// the reason. When the connection ends first, the stream waits for the next one.
func TestAnOpeningStreamTellsWhy(t *testing.T) {
	open := func() (rc *linkresume.Conn, server net.Conn, lost chan struct{}) {
		a, b := net.Pipe()
		t.Cleanup(func() { _, _ = a.Close(), b.Close() })
		_ = b.SetDeadline(time.Now().Add(5 * time.Second))
		lost = make(chan struct{})
		rc = linkresume.New(linkresume.Options{OnLost: func() { close(lost) }})
		t.Cleanup(func() { rc.Fail(io.EOF) })
		_ = rc.SetDeadline(time.Now().Add(5 * time.Second))
		st := cutWrites{commandPipe{conn: a}, make(chan struct{}, 1)}
		go rc.Attach(&openingStream{Stream: st, link: rc}, 0)
		<-st.wrote
		return rc, b, lost
	}
	rc, b, _ := open()
	reply := session.ErrorMsg{Code: session.CodeNotAuthorized, Message: "no link for this key"}
	if err := frame.NewWriter(b).WriteFrame(frame.TypeError, reply.Append(nil)); err != nil {
		t.Fatal(err)
	}
	if _, err := rc.Read(make([]byte, 1)); !errors.Is(err, ErrLinkRefused) {
		t.Errorf("a refused stream reads %v, want the refusal", err)
	}
	rc, b, lost := open()
	_ = b.Close()
	select {
	case <-lost:
	case <-time.After(5 * time.Second):
		t.Fatal("the stream did not see that its connection ended")
	}
	if err := rc.Err(); err != nil {
		t.Errorf("a lost connection ended the stream: %v", err)
	}
}
