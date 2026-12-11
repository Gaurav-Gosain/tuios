package trpserver

import (
	"bufio"
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/session"
	"tuios.dev/trp/transport"
)

func TestLinkCommandReadsTheShellQuoting(t *testing.T) {
	cases := []struct {
		cmd  string
		name string
		ok   bool
	}{
		{"/usr/local/bin/tuios stdio-proxy --as laptop", "laptop", true},
		{"tuios stdio-proxy", "", true},
		{"tuios stdio-proxy --as=phone", "phone", true},
		{"'/opt/My Apps/tuios' stdio-proxy --as phone", "phone", true},
		{"\"/opt/My Apps/tuios\" stdio-proxy --as phone", "phone", true},
		{"/opt/My\\ Apps/tuios stdio-proxy --as phone", "phone", true},
		{"sh -c tuios stdio-proxy --as phone", "", false},
		{"sh -c 'tuios stdio-proxy --as phone'", "", false},
		{"echo tuios stdio-proxy", "", false},
		{"env tuios stdio-proxy", "", false},
		{"FOO=1 tuios stdio-proxy", "", false},
		{"tuios stdio-proxy; bash", "", false},
		{"tuios stdio-proxy && bash", "", false},
		{"tuios stdio-proxy | bash", "", false},
		{"tuios stdio-proxy --as \"$(id)\"", "", false},
		{"tuios stdio-proxy --as `id`", "", false},
		{"tuios stdio-proxy\nbash", "", false},
		{"'tuios stdio-proxy'", "", false},
		{"'/opt/My Apps/tuios stdio-proxy --as phone", "", false},
		{"tuios stdio-proxy --as phone extra", "", false},
		{"tuios stdio-proxy --as ../x", "", false},
		{"/usr/bin/tuios-other stdio-proxy", "", false},
		{"bash", "", false},
		{"/usr/local/bin/tuios stdio-proxy --as phone --pair ABCDEFGHIJKLMNOPQRSTUVWXYZ", "phone", true},
		{"tuios stdio-proxy --pair ABC234 --as phone", "phone", true},
		{"tuios stdio-proxy --as=phone --pair=ABC234", "phone", true},
		{"tuios stdio-proxy --as phone --pair", "", false},
		{"tuios stdio-proxy --pair ABC234", "", false},
		{"tuios stdio-proxy --as phone --pair a/b", "", false},
		{"tuios stdio-proxy --as phone --pair ''", "", false},
		{"tuios stdio-proxy --as phone --as laptop", "", false},
		{"tuios stdio-proxy --as phone --pair A --pair B", "", false},
	}
	for _, c := range cases {
		k, ok := linkCommand(c.cmd)
		if ok != c.ok || k.peer != c.name {
			t.Errorf("ASSERTION: linkCommand(%q) = %q, %v, want %q, %v", c.cmd, k.peer, ok, c.name, c.ok)
		}
		if ok && strings.Contains(c.cmd, "--pair") && !strings.HasSuffix(c.cmd, k.pair) && !strings.Contains(c.cmd, " "+k.pair+" ") {
			t.Errorf("ASSERTION: linkCommand(%q) read the pair id %q", c.cmd, k.pair)
		}
	}
}

type pipeStream struct {
	net.Conn
	mu          sync.Mutex
	closedWrite bool
	closed      bool
}

func (s *pipeStream) CloseWrite() error {
	s.mu.Lock()
	s.closedWrite = true
	s.mu.Unlock()
	return nil
}

func (s *pipeStream) Close() error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	return s.Conn.Close()
}

func (s *pipeStream) Abort(uint64) { _ = s.Close() }

func (s *pipeStream) ID() uint64 { return 1 }

func (s *pipeStream) state() (closedWrite, closed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closedWrite, s.closed
}

func linkDaemon(t *testing.T, serve func(net.Conn)) (string, <-chan struct{}) {
	t.Helper()
	dir, err := os.MkdirTemp("", "trpi")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "d.sock")
	ln, err := net.Listen("unix", sock+".link")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	ended := make(chan struct{}, 16)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { ended <- struct{}{} }()
				if _, err := bufio.NewReader(c).ReadBytes('\n'); err != nil {
					_ = c.Close()
					return
				}
				_, _ = io.WriteString(c, `{"id":0,"result":{}}`+"\n")
				serve(c)
			}()
		}
	}()
	return sock, ended
}

func linkSession(sock string, rtt func() transport.RTTStats) (*clientSession, *linkConn) {
	cs := &clientSession{s: &Server{cfg: Config{SocketPath: sock}}, q: newQuota(Limits{}.withDefaults())}
	return cs, &linkConn{ctx: context.Background(), pacer: session.NewPacer(rtt)}
}

func (q *quota) heldConns() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.conns
}

// TestLinkBulkGoesThroughThePacer checks that the server writes a link-bulk
// stream through the connection's bulk-lane pacer, in chunks the pacer can
// space, and never paces a link stream. The pacer reads the round trip time
// on each wait, so the count of reads is the count of paced chunks. That
// paced writes keep keystrokes fast on a slow link is the trp test
// TestE2EPacedAcceptedBulkKeepsKeystrokesFast.
func TestLinkBulkGoesThroughThePacer(t *testing.T) {
	const size = 128 << 10
	sock, _ := linkDaemon(t, func(c net.Conn) {
		_, _ = c.Write(make([]byte, size))
		_ = c.Close()
	})
	for _, fam := range []frame.Family{frame.FamilyLink, frame.FamilyLinkBulk} {
		var waits atomic.Int64
		cs, lc := linkSession(sock, func() transport.RTTStats {
			waits.Add(1)
			return transport.RTTStats{}
		})
		srvEnd, cliEnd := net.Pipe()
		go cs.serveLink(lc, session.StreamOpen{Family: uint32(fam)}, &pipeStream{Conn: srvEnd})
		_ = cliEnd.SetDeadline(time.Now().Add(20 * time.Second))
		got, err := io.ReadAll(cliEnd)
		if err != nil || len(got) < size {
			t.Fatalf("the %s stream gave %d bytes: %v", fam, len(got), err)
		}
		n := waits.Load()
		switch {
		case fam == frame.FamilyLinkBulk && n < size/(16<<10):
			t.Fatalf("ASSERTION: the link-bulk stream wrote %d bytes in %d paced chunks, want at least %d", size, n, size/(16<<10))
		case fam == frame.FamilyLink && n != 0:
			t.Fatalf("ASSERTION: the link stream went through the pacer %d times", n)
		}
	}
}

// TestLinkEndsWhenTheDaemonEnds checks that a link stream without half_close
// ends as a whole when the daemon closes its side: the server closes the
// stream, gives back the daemon connection and returns, while the hub never
// closes its side. With half_close the server only closes its write side and
// waits for the hub.
func TestLinkEndsWhenTheDaemonEnds(t *testing.T) {
	sock, ended := linkDaemon(t, func(c net.Conn) {
		_, _ = io.WriteString(c, "bye")
		_ = c.Close()
	})
	for _, half := range []bool{false, true} {
		cs, lc := linkSession(sock, func() transport.RTTStats { return transport.RTTStats{} })
		srvEnd, cliEnd := net.Pipe()
		st := &pipeStream{Conn: srvEnd}
		link := []byte(`{"half_close":false}`)
		if half {
			link = []byte(`{"half_close":true}`)
		}
		done := make(chan struct{})
		go func() {
			defer close(done)
			cs.serveLink(lc, session.StreamOpen{Family: uint32(frame.FamilyLink), Link: link}, st)
		}()
		go func() { _, _ = io.Copy(io.Discard, cliEnd) }()
		select {
		case <-ended:
		case <-time.After(10 * time.Second):
			t.Fatal("the daemon never served the link")
		}
		if !half {
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				cw, _ := st.state()
				t.Fatalf("ASSERTION: the server held the link after the daemon ended: closed write %v, %d daemon connections held", cw, cs.q.heldConns())
			}
			if _, closed := st.state(); !closed {
				t.Fatal("ASSERTION: the server did not close the stream")
			}
			if n := cs.q.heldConns(); n != 0 {
				t.Fatalf("ASSERTION: %d daemon connections still held", n)
			}
			_ = cliEnd.Close()
			continue
		}
		deadline := time.Now().Add(10 * time.Second)
		for cw, _ := st.state(); !cw; cw, _ = st.state() {
			if time.Now().After(deadline) {
				t.Fatal("ASSERTION: with half_close the server did not close its write side")
			}
			time.Sleep(10 * time.Millisecond)
		}
		select {
		case <-done:
			t.Fatal("ASSERTION: with half_close the server ended the link before the hub closed")
		case <-time.After(200 * time.Millisecond):
		}
		_ = cliEnd.Close()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("ASSERTION: the server held the link after the hub closed")
		}
		if n := cs.q.heldConns(); n != 0 {
			t.Fatalf("ASSERTION: %d daemon connections still held", n)
		}
	}
}
