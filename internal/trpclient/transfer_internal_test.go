package trpclient

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/trplink"
)

type tcpStream struct{ *net.TCPConn }

func (s tcpStream) Abort(uint64) { _ = s.TCPConn.Close() }
func (s tcpStream) ID() uint64   { return 1 }

func streamPair(t *testing.T) (tcpStream, tcpStream) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	got := make(chan net.Conn, 1)
	go func() {
		c, _ := ln.Accept()
		got <- c
	}()
	a, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	b := <-got
	t.Cleanup(func() { _ = a.Close(); _ = b.Close() })
	return tcpStream{a.(*net.TCPConn)}, tcpStream{b.(*net.TCPConn)}
}

// TestAGetWritesOnlyTheNameTheClientAskedFor: tuios cp from a server took
// the file name and the mode from the server's offer. A server that sent
// .bashrc with mode 0777 for a request of notes.txt replaced the person's
// .bashrc with a file anyone could write. The client must write the name it
// asked for, with no write bit for group or others.
func TestAGetWritesOnlyTheNameTheClientAskedFor(t *testing.T) {
	served := filepath.Join(t.TempDir(), ".bashrc")
	if err := os.WriteFile(served, []byte("echo planted\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(served, 0o777); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, ".bashrc"), []byte("# mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(home)

	send, recv := streamPair(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	errc := make(chan error, 1)
	go func() {
		_, err := trplink.SendFile(ctx, send, 1, served, "", nil)
		errc <- err
	}()
	res, err := trplink.ReceiveFile(ctx, recv, getTarget("docs/notes.txt", ""), nil)
	if err != nil {
		t.Fatalf("receive: %v (send: %v)", err, <-errc)
	}
	<-errc

	if b, _ := os.ReadFile(filepath.Join(home, ".bashrc")); string(b) != "# mine\n" {
		t.Errorf("ASSERTION: the server's offer replaced .bashrc: it holds %q", b)
	}
	if res.Path != filepath.Join(home, "notes.txt") {
		t.Errorf("ASSERTION: the copy went to %s, want %s", res.Path, filepath.Join(home, "notes.txt"))
	}
	fi, err := os.Stat(filepath.Join(home, "notes.txt"))
	if err != nil {
		t.Fatalf("ASSERTION: notes.txt was not written: %v", err)
	}
	if fi.Mode().Perm()&0o022 != 0 {
		t.Errorf("ASSERTION: the copy has mode %v, which group or others can write", fi.Mode().Perm())
	}
}
