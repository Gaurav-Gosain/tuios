package session

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"tuios.dev/trp/frame"
	"tuios.dev/trp/internal/linkshim"
	"tuios.dev/trp/transport"
)

type fakePane struct {
	ring  *OutputRing
	input InputState

	mu      sync.Mutex
	applied [][]byte
}

func (p *fakePane) write(b []byte) error {
	p.mu.Lock()
	p.applied = append(p.applied, append([]byte(nil), b...))
	p.mu.Unlock()
	return nil
}

type resumeServer struct {
	id       *transport.Identity
	shim     *linkshim.Shim
	pane     *fakePane
	sessions chan *ServerSession
}

const beat = 200 * time.Millisecond

func startResumeServer(t *testing.T, signer ssh.Signer) *resumeServer {
	t.Helper()
	id, err := transport.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	l, err := transport.Listen("127.0.0.1:0", id, transport.ListenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	prof := linkshim.Profile{Delay: 10 * time.Millisecond}
	sh, err := linkshim.New(l.Addr().String(), prof, prof, 5)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ServerConfig{Authorizer: authorizedFile(t, keyLine(signer, "me")), TokenKey: NewTokenKey()}
	s := &resumeServer{id: id, shim: sh, pane: &fakePane{ring: NewOutputRing(1 << 20)}, sessions: make(chan *ServerSession, 8)}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() {
		if err := sh.DialError(); err != nil {
			t.Logf("the link shim could not reach the server: %v", err)
		}
		cancel()
		_ = sh.Close()
		_ = l.Shutdown()
	})
	go func() {
		for i := 0; ctx.Err() == nil; i++ {
			_, _ = fmt.Fprintf(s.pane.ring, "line %06d of the pane output\n", i)
			time.Sleep(2 * time.Millisecond)
		}
	}()
	go func() {
		for {
			c, err := l.Accept(ctx)
			if err != nil {
				return
			}
			go s.serve(ctx, c, cfg)
		}
	}()
	return s
}

func (s *resumeServer) serve(ctx context.Context, c transport.Conn, cfg *ServerConfig) {
	sess, err := Accept(ctx, c, cfg)
	if err != nil {
		return
	}
	s.sessions <- sess
	ctl := ServerControl(sess, beat)
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		<-ctl.Done()
		cancel()
		_ = c.CloseWithError(CodeTimeout, "")
	}()
	var from uint64
	for _, p := range sess.Panes {
		if p.Pane == "p" {
			from = p.Seq
		}
	}
	go func() {
		st, err := OpenStream(cctx, c, StreamOpen{Family: uint32(frame.FamilyPaneOutput), Pane: "p"}, nil)
		if err != nil {
			return
		}
		_ = ServePaneOutput(cctx, st, "p", s.pane.ring, from)
	}()
	for {
		open, st, err := AcceptStream(cctx, c)
		if err != nil {
			return
		}
		if frame.Family(open.Family) == frame.FamilyInput {
			go func() { _ = ServeInput(cctx, st, &s.pane.input, s.pane.write) }()
		}
	}
}

type resumeClient struct {
	signer ssh.Signer
	dialer *transport.Dialer
	addr   string
	log    *InputLog

	mu     sync.Mutex
	got    bytes.Buffer
	seq    uint64
	token  []byte
	sender *InputSender
}

func (c *resumeClient) connect(t *testing.T) (transport.Conn, *ClientSession, *Control) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var conn transport.Conn
	var cs *ClientSession
	for try := 0; ; try++ {
		var err error
		conn, err = c.dialer.Dial(ctx, c.addr)
		if err != nil {
			t.Fatal(err)
		}
		c.mu.Lock()
		hello := &ClientConfig{Signers: []ssh.Signer{c.signer}, ResumeToken: c.token, Panes: []PaneSeq{{Pane: "p", Seq: c.seq}}}
		c.mu.Unlock()
		cs, err = Handshake(ctx, conn, hello)
		if err == nil {
			break
		}
		var ce *transport.CloseError
		if try > 0 || !errors.As(err, &ce) || ce.Code != transport.CodeQUICStalled {
			t.Fatalf("handshake: %v", err)
		}
	}
	c.mu.Lock()
	c.token = cs.ResumeToken
	c.mu.Unlock()
	ctl := ClientControl(cs, beat)
	_, st, err := AcceptStream(ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	out, err := ReadPaneOutput(st)
	if err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	if out.Gap || out.Seq != c.seq {
		c.mu.Unlock()
		t.Fatalf("the server resumed at %d (gap %v), the client holds %d", out.Seq, out.Gap, c.seq)
	}
	c.mu.Unlock()
	go func() {
		buf := make([]byte, 32<<10)
		for {
			n, err := out.Read(buf)
			c.mu.Lock()
			c.got.Write(buf[:n])
			c.seq = out.Seq
			c.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	in, err := OpenStream(ctx, conn, StreamOpen{Family: uint32(frame.FamilyInput), Pane: "p"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	sender, err := NewInputSender(in, c.log)
	if err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	c.sender = sender
	c.mu.Unlock()
	return conn, cs, ctl
}

func (c *resumeClient) send(data string) {
	c.mu.Lock()
	s := c.sender
	c.mu.Unlock()
	if s == nil {
		_, _ = c.log.Add([]byte(data))
		return
	}
	go func() { _ = s.Send([]byte(data)) }()
}

func TestE2EResumeAfterTheLinkDrops(t *testing.T) {
	cases := []struct {
		name     string
		cut      func(*linkshim.Shim, bool)
		wantKind transport.Kind
	}{
		{"outage", func(s *linkshim.Shim, on bool) { s.Outage(on) }, transport.KindQUIC},
		{"udp blocked", func(s *linkshim.Shim, on bool) { s.BlockUDP(on) }, transport.KindTCP},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			me := newSigner(t)
			srv := startResumeServer(t, me)
			cl := &resumeClient{
				signer: me,
				dialer: &transport.Dialer{Pin: srv.id.Pin(), Failures: transport.NewFailureCache("")},
				addr:   srv.shim.Addr(),
				log:    NewInputLog(),
			}
			conn, cs, ctl := cl.connect(t)
			if conn.Kind() != transport.KindQUIC {
				t.Fatalf("first connection is %v", conn.Kind())
			}
			first := <-srv.sessions
			const keys = 60
			for i := 1; i <= keys/2; i++ {
				cl.send(fmt.Sprintf("k%02d", i))
				time.Sleep(5 * time.Millisecond)
			}
			tc.cut(srv.shim, true)
			cut := true
			for i := keys/2 + 1; i <= keys*3/4; i++ {
				cl.send(fmt.Sprintf("k%02d", i))
				time.Sleep(5 * time.Millisecond)
			}
			select {
			case <-ctl.Done():
			case <-time.After(5 * time.Second):
				t.Fatal("the heartbeat did not notice the dead link")
			}
			if !errors.Is(ctl.Err(), ErrPeerSilent) {
				t.Fatalf("control ended with %v, want ErrPeerSilent", ctl.Err())
			}
			_ = conn.CloseWithError(0, "")
			cl.mu.Lock()
			cl.sender = nil
			held := len(cl.log.Unacked())
			seqAtCut := cl.seq
			cl.mu.Unlock()
			if held == 0 {
				t.Fatal("no input waited for an ack, so the test did not test input resume")
			}
			if seqAtCut == 0 {
				t.Fatal("no output arrived before the cut")
			}
			if tc.wantKind == transport.KindQUIC {
				tc.cut(srv.shim, false)
				cut = false
			}
			conn2, cs2, _ := cl.connect(t)
			second := <-srv.sessions
			if conn2.Kind() != tc.wantKind {
				t.Fatalf("the new connection is %v, want %v", conn2.Kind(), tc.wantKind)
			}
			if !cs2.Resumed || cs2.ID != cs.ID || !second.Resumed || second.ID != first.ID {
				t.Fatal("the new connection did not resume the session")
			}
			for i := keys*3/4 + 1; i <= keys; i++ {
				cl.send(fmt.Sprintf("k%02d", i))
				time.Sleep(5 * time.Millisecond)
			}
			if cut {
				tc.cut(srv.shim, false)
			}
			deadline := time.Now().Add(15 * time.Second)
			for {
				srv.pane.mu.Lock()
				n := len(srv.pane.applied)
				srv.pane.mu.Unlock()
				if n >= keys && len(cl.log.Unacked()) == 0 {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("the server wrote %d of %d inputs", n, keys)
				}
				time.Sleep(20 * time.Millisecond)
			}
			srv.pane.mu.Lock()
			for i, b := range srv.pane.applied {
				if want := fmt.Sprintf("k%02d", i+1); string(b) != want {
					srv.pane.mu.Unlock()
					t.Fatalf("input %d is %q, want %q: lost, doubled or out of order", i, b, want)
				}
			}
			if len(srv.pane.applied) != keys {
				t.Fatalf("the server wrote %d inputs, want %d", len(srv.pane.applied), keys)
			}
			srv.pane.mu.Unlock()

			deadline = time.Now().Add(10 * time.Second)
			for {
				cl.mu.Lock()
				got := cl.got.Len()
				cl.mu.Unlock()
				if uint64(got) > seqAtCut+64<<10 {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("output did not flow after the resume")
				}
				time.Sleep(20 * time.Millisecond)
			}
			cl.mu.Lock()
			got := append([]byte(nil), cl.got.Bytes()...)
			cl.mu.Unlock()
			want := make([]byte, 0, len(got))
			want, at, _ := srv.pane.ring.ReadAt(want, 0)
			if at != 0 || len(want) < len(got) {
				t.Fatalf("the ring no longer holds the start: at %d, %d bytes", at, len(want))
			}
			if !bytes.Equal(got, want[:len(got)]) {
				i := 0
				for i < len(got) && got[i] == want[i] {
					i++
				}
				t.Fatalf("output differs from the pane at byte %d of %d: lost or doubled across the resume", i, len(got))
			}
		})
	}
}

func TestE2EInputDuplicatesAreDropped(t *testing.T) {
	c, s := pair(t, true, linkshim.Profile{})
	ctx := ctx10(t)
	pane := &fakePane{}
	errc := make(chan error, 1)
	go func() {
		_, st, err := AcceptStream(ctx, s)
		if err != nil {
			errc <- err
			return
		}
		errc <- ServeInput(ctx, st, &pane.input, pane.write)
	}()
	st, err := OpenStream(ctx, c, StreamOpen{Family: uint32(frame.FamilyInput), Pane: "p"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	w := frame.NewWriter(st)
	for _, seq := range []uint64{1, 2, 2, 1, 3, 5} {
		in := Input{Seq: seq, Data: []byte{byte('0' + seq)}}
		if err := w.WriteFrame(frame.TypeInput, in.Append(nil)); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case err := <-errc:
		if !errors.Is(err, ErrProtocol) {
			t.Fatalf("a skipped seq ended the stream with %v, want ErrProtocol", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a skipped seq did not end the stream")
	}
	pane.mu.Lock()
	defer pane.mu.Unlock()
	if got := bytes.Join(pane.applied, nil); string(got) != "123" {
		t.Fatalf("the server wrote %q, want each of 1, 2, 3 once", got)
	}
}
