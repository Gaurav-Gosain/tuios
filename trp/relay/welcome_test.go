package relay

import (
	"bufio"
	"bytes"
	"net"
	"testing"
	"time"
)

func TestFailedWelcomeReleasesQueue(t *testing.T) {
	s, err := NewServer(Config{URL: "https://relay.example"})
	if err != nil {
		t.Fatal(err)
	}
	key := newKey(t)
	binding := make([]byte, BindingLen)
	hello := Hello{Node: NodeOf(key), Sig: SignProof(key, s.URL(), binding)}
	r := bufio.NewReader(bytes.NewReader(encodeFrame(TypeHello, hello.Append(nil))))
	local, remote := net.Pipe()
	defer func() { _ = local.Close() }()
	defer func() { _ = remote.Close() }()
	_ = remote.SetDeadline(time.Now().Add(5 * time.Second))
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.serve(local, r, "", binding)
	}()
	var first [1]byte
	if _, err := remote.Read(first[:]); err != nil {
		t.Fatal(err)
	}
	s.Health("maintenance")
	if s.Stats().QueuedBytes == 0 {
		t.Fatal("The relay did not queue the health message.")
	}
	_ = remote.Close()
	<-done
	if got := s.Stats().QueuedBytes; got != 0 {
		t.Fatalf("The relay still reserves %d bytes after the connection ends.", got)
	}
}
