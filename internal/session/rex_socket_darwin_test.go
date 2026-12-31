package session

import (
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

func TestDarwinMissingRexSocket(t *testing.T) {
	for _, action := range []string{"created", "cancelled", "already present"} {
		t.Run(action, func(t *testing.T) {
			root := testutil.RuntimeDir(t)
			dir := filepath.Join(root, "rex")
			path := filepath.Join(dir, "server.sock")
			t.Setenv("XDG_RUNTIME_DIR", root)
			t.Setenv("REX_SERVER", "")
			w := &rexWatch{source: "local", target: rexDirLocal, stop: make(chan struct{})}
			t.Cleanup(func() {
				if !w.stopped() {
					close(w.stop)
				}
			})
			listen := func() {
				if err := os.MkdirAll(dir, 0o700); err != nil {
					t.Fatal(err)
				}
				l, err := net.Listen("unix", path)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = l.Close() })
			}
			if action == "already present" {
				listen()
			}
			done := make(chan bool, 1)
			go func() { done <- w.waitForLocalSocket() }()
			if action != "already present" {
				select {
				case <-done:
					t.Fatal("The wait ended before the socket appeared.")
				case <-time.After(30 * time.Millisecond):
				}
				if action == "cancelled" {
					close(w.stop)
				} else {
					listen()
				}
			}
			select {
			case ready := <-done:
				if ready != (action != "cancelled") {
					t.Fatalf("Socket ready = %v after %s", ready, action)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("The socket wait did not end.")
			}
		})
	}
}
