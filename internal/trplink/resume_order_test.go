package trplink

import (
	"bytes"
	"context"
	"io"
	"testing"
	"testing/synctest"
	"time"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/msg"
	"tuios.dev/trp/transport"
)

type resumeStream struct {
	transport.Stream
	data bytes.Buffer
}

func (s *resumeStream) Read(b []byte) (int, error)       { return s.data.Read(b) }
func (s *resumeStream) Write(b []byte) (int, error)      { return len(b), nil }
func (s *resumeStream) SetReadDeadline(time.Time) error  { return nil }
func (s *resumeStream) SetWriteDeadline(time.Time) error { return nil }

func TestResumeWaitsForPreviousDelivery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var in Inbox
		out := NewOutbox(1024)
		release := make(chan struct{})
		got := make(chan string, 2)
		deliver := func(m Message) error {
			if string(m.Data) == "first" {
				<-release
			}
			got <- string(m.Data)
			return nil
		}
		send := func(ctx context.Context, seq uint64, text string) {
			st := new(resumeStream)
			f := msg.Attach{Seq: seq, Data: []byte(text)}
			if err := frame.NewWriter(&st.data).WriteFrame(frame.TypeAttach, f.AppendProto(nil)); err != nil {
				t.Fatal(err)
			}
			go func() {
				if err := Run(ctx, st, out, &in, deliver); err != io.EOF && err != ctx.Err() {
					t.Errorf("The stream ended with %v.", err)
				}
			}()
			synctest.Wait()
		}
		send(t.Context(), 1, "first")
		ctx, cancel := context.WithCancel(t.Context())
		send(ctx, 2, "second")
		cancel()
		synctest.Wait()
		if seq := in.Received(); seq != 1 {
			t.Errorf("The cancelled reader advanced the sequence to %d.", seq)
		}
		send(t.Context(), 2, "second")
		close(release)
		synctest.Wait()
		if len(got) != 2 {
			t.Fatalf("The client received %d messages.", len(got))
		}
		if first, second := <-got, <-got; first != "first" || second != "second" {
			t.Errorf("The client received %q before %q.", first, second)
		}
	})
}
