package session

import (
	"fmt"
	"testing"
	"time"

	"tuios.dev/trp/transport"
)

// TestE2EInputTypedWhileTheLinkIsDown types more inputs than the log holds
// while the client has no connection, as a pointer does that moves over a
// program with mouse reports on. After the client is back, the server must
// write the inputs that the log kept, in order and with no hole, and a key
// typed after that must reach the pane.
//
// Before the fix the log dropped its oldest inputs. The first input the
// server then saw skipped ahead, so the server ended the stream with a
// protocol error, on each new stream, for as long as the client ran.
//
// Mutant: with the limit check removed from InputLog.Add and the old trim put
// back, the test fails at "the server wrote 0 inputs, the log kept 4096".
func TestE2EInputTypedWhileTheLinkIsDown(t *testing.T) {
	me := newSigner(t)
	srv := startResumeServer(t, me)
	cl := &resumeClient{
		signer: me,
		dialer: &transport.Dialer{Pin: srv.id.Pin(), Failures: transport.NewFailureCache("")},
		addr:   srv.shim.Addr(),
		log:    NewInputLog(),
	}
	const typed = maxHeldInputs + 900
	for i := 1; i <= typed; i++ {
		cl.send(fmt.Sprintf("k%05d", i))
	}
	kept := len(cl.log.Unacked())
	if kept == 0 || kept >= typed {
		t.Fatalf("CONTROL: the log holds %d of %d inputs, so it has no limit to test", kept, typed)
	}
	cl.connect(t)
	<-srv.sessions
	applied := func() []string {
		srv.pane.mu.Lock()
		defer srv.pane.mu.Unlock()
		out := make([]string, len(srv.pane.applied))
		for i, b := range srv.pane.applied {
			out[i] = string(b)
		}
		return out
	}
	deadline := time.Now().Add(15 * time.Second)
	for len(applied()) < kept && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	got := applied()
	if len(got) != kept {
		t.Fatalf("ASSERTION: the server wrote %d inputs, the log kept %d", len(got), kept)
	}
	for i, s := range got {
		if want := fmt.Sprintf("k%05d", i+1); s != want {
			t.Fatalf("ASSERTION: input %d on the pane is %q, want %q: the pane got a hole or a wrong order", i, s, want)
		}
	}
	deadline = time.Now().Add(10 * time.Second)
	for {
		cl.send("after")
		time.Sleep(100 * time.Millisecond)
		if got := applied(); len(got) > kept && got[len(got)-1] == "after" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("ASSERTION: a key typed after the client came back never reached the pane (%d inputs written)", len(applied()))
		}
	}
}

func TestDiscardPendingPreservesInputSequence(t *testing.T) {
	log := NewInputLog()
	for _, data := range []string{"ok", "old command", "\r"} {
		if _, err := log.Add([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	log.Ack(1)
	if !log.DiscardPending() || log.DiscardPending() {
		t.Fatal("expected to discard pending input once")
	}
	if _, err := log.Add([]byte("new")); err != nil {
		t.Fatal(err)
	}
	in := log.Unacked()
	if len(in) != 3 || in[0].Seq != 2 || in[1].Seq != 3 || in[2].Seq != 4 || len(in[0].Data)+len(in[1].Data) != 0 || string(in[2].Data) != "new" {
		t.Fatalf("after reconnect got %+v", in)
	}
}
