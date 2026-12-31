package session

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"testing"
	"time"
)

type receiptFederation struct {
	countingFederation
	receipt string
}

func (f *receiptFederation) OpenConnection(context.Context, string) (io.ReadWriteCloser, error) {
	return &scriptedStream{reply: `{"id":1,"result":{"pane":"12345678","resumed":true` + f.receipt + "}}\n"}, nil
}

// Reconnect on the first attempt, without ever showing "reconnecting".
// The sender can finish before the resume or still own bytes in its queue.
func TestRemoteInputReceipt(t *testing.T) {
	for _, tc := range []struct {
		name, receipt string
		queued        bool
		want          int
	}{
		{"delivered", `,"input_bytes":3`, false, 0},
		{"partial", `,"input_bytes":2`, false, 1},
		{"none", `,"input_bytes":0`, false, 1},
		{"queued", `,"input_bytes":0`, true, 1},
		{"older host", "", false, 0},
		{"older host with queued input", "", true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fed := &receiptFederation{receipt: tc.receipt}
			stream := &scriptedStream{}
			p := &remotePane{id: "12345678", fed: fed, stream: stream, br: bufio.NewReader(stream), grace: time.Second, sending: true}
			updates := 0
			p.onLinkChange = func() { updates++ }
			if _, err := p.Write([]byte("abc")); err != nil {
				t.Fatal(err)
			}
			if !tc.queued {
				p.send()
			}
			if err := p.reconnect(io.EOF); err != nil {
				t.Fatal(err)
			}
			p.send()
			if err := p.reconnect(io.EOF); err != nil {
				t.Fatal(err)
			}
			if p.lostKeys() != tc.want || updates != tc.want {
				t.Fatalf("Got %d losses and %d updates. Expected %d of each.", p.lostKeys(), updates, tc.want)
			}
		})
	}
}

// A large prefix makes a counter reset to zero miss the second loss.
// Keeping the first unsent suffix instead would warn on a clean reconnect.
func TestRemoteInputReceiptAfterLoss(t *testing.T) {
	const prefix = 1 << 20
	for _, tc := range []struct {
		name    string
		missing int
		want    int
	}{
		{"second loss", 1, 2},
		{"clean reconnect", 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fed := &receiptFederation{}
			stream := &scriptedStream{}
			p := &remotePane{id: "12345678", fed: fed, stream: stream, br: bufio.NewReader(stream), grace: time.Second}
			updates := 0
			p.onLinkChange = func() { updates++ }
			reconnect := func(input []byte, received, want int) {
				t.Helper()
				p.sending = true
				if _, err := p.Write(input); err != nil {
					t.Fatal(err)
				}
				p.send()
				fed.receipt = fmt.Sprintf(`,"input_bytes":%d`, received)
				if err := p.reconnect(io.EOF); err != nil {
					t.Fatal(err)
				}
				if p.lostKeys() != want || updates != want {
					t.Fatalf("After %d received bytes, got %d losses and %d updates. Expected %d of each.", received, p.lostKeys(), updates, want)
				}
			}
			reconnect(bytes.Repeat([]byte("x"), prefix+3), prefix, 1)
			received := prefix + len("next") - tc.missing
			reconnect([]byte("next"), received, tc.want)
			reconnect([]byte("ok"), received+len("ok"), tc.want)
		})
	}
}

type receiptPTY struct {
	expiryPTY
	data []byte
}

func (p *receiptPTY) Write(b []byte) (int, error) {
	p.data = append(p.data, b...)
	return len(b), nil
}

func TestHostedInputReceiptStopsAtReattach(t *testing.T) {
	old, next := &captureConn{}, &captureConn{}
	pty := &receiptPTY{}
	hp := &hostedPane{conn: old, pty: pty, id: "12345678", resumeToken: "test"}
	d := &Daemon{hostedPanes: map[string]*hostedPane{hp.id: hp}}
	w := lockedInput{hp, old}
	hp.writeInput([]byte("reply"))
	if _, err := w.Write([]byte("abc")); err != nil {
		t.Fatal(err)
	}
	cs := &connState{conn: next}
	resp, err := d.resumeHostedPane(cs, &hostedResume{Pane: hp.id, Token: hp.resumeToken})
	if err != nil {
		t.Fatal(err)
	}
	defer cs.abandon()
	if n := resp.(map[string]any)["input_bytes"]; n != uint64(3) {
		t.Fatalf("The host reported %v bytes. Expected only the three bytes from the owner.", n)
	}
	if _, err := w.Write([]byte("late")); err != io.ErrClosedPipe || string(pty.data) != "replyabc" {
		t.Fatalf("The old connection wrote after reattach. Input %q, error %v.", pty.data, err)
	}
}
