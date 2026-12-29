package trplink

import (
	"bytes"
	"context"
	"testing"
	"testing/synctest"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/msg"
)

func TestCancelWhileWaitingForResetReason(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var buf bytes.Buffer
		f := msg.Attach{Seq: 1, Data: []byte("outstanding")}
		if err := frame.NewWriter(&buf).WriteFrame(frame.TypeAttach, f.AppendProto(nil)); err != nil {
			t.Fatal(err)
		}
		st := &refusingStream{cut: make(chan struct{}), why: bytes.NewReader(buf.Bytes())}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		entered := make(chan struct{})
		release := make(chan struct{})
		defer close(release)
		returned := make(chan error, 1)
		go func() {
			returned <- Run(ctx, st, NewOutbox(1024), new(Inbox), func(Message) error {
				close(entered)
				<-release
				return ctx.Err()
			})
		}()
		<-entered
		cancel()
		synctest.Wait()
		select {
		case err := <-returned:
			if err != context.Canceled {
				t.Errorf("The cancelled run returned %v.", err)
			}
		default:
			t.Error("The old connection still waits for the blocked callback after cancellation.")
		}
	})
}
