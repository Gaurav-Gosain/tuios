package trplink

import (
	"bytes"
	"errors"
	"io"
	"testing"
	"time"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/msg"
	"tuios.dev/trp/transport"
)

type refusingStream struct {
	transport.Stream
	takes int
	cut   chan struct{}
	why   *bytes.Reader
}

func (s *refusingStream) Write(p []byte) (int, error) {
	if s.takes > 0 {
		s.takes--
		return len(p), nil
	}
	select {
	case <-s.cut:
	default:
		close(s.cut)
	}
	return 0, transport.ErrStreamReset
}

func (s *refusingStream) Read(p []byte) (int, error) {
	<-s.cut
	time.Sleep(50 * time.Millisecond)
	return s.why.Read(p)
}

func (s *refusingStream) SetReadDeadline(time.Time) error  { return nil }
func (s *refusingStream) SetWriteDeadline(time.Time) error { return nil }

// TestRunGivesTheReasonOfARefusal: a peer that refuses the attach stops
// reading, so a write can fail before the reason is read. Run must give the
// reason, whichever write fails, and not the failed write.
func TestRunGivesTheReasonOfARefusal(t *testing.T) {
	for takes := range 2 {
		var why bytes.Buffer
		e := msg.Error{Message: "not for this key"}
		if err := frame.NewWriter(&why).WriteFrame(frame.TypeError, e.AppendProto(nil)); err != nil {
			t.Fatal(err)
		}
		out := NewOutbox(1 << 20)
		if err := out.Add(Message{Data: []byte("hello")}); err != nil {
			t.Fatal(err)
		}
		st := &refusingStream{takes: takes, cut: make(chan struct{}), why: bytes.NewReader(why.Bytes())}
		var in Inbox
		err := Run(t.Context(), st, out, &in, func(Message) error { return nil })
		if pe, ok := errors.AsType[*PeerError](err); !ok || pe.Message != e.Message {
			t.Errorf("with %d writes taken Run gives %v, want the reason of the peer", takes, err)
		}
		st = &refusingStream{takes: takes, cut: make(chan struct{}), why: bytes.NewReader(nil)}
		if err := Run(t.Context(), st, out, &in, func(Message) error { return nil }); !errors.Is(err, io.EOF) {
			t.Errorf("with %d writes taken and no reason Run gives %v, want EOF", takes, err)
		}
	}
}
