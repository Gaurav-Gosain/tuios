package session

import (
	"os"
	"runtime"
	"testing"
	"time"
	"weak"
)

func watchPaneExit(t *testing.T, mux *epollMux, fd int, done chan struct{}) weak.Pointer[PTY] {
	t.Helper()
	pane := new(PTY)
	ref := weak.Make(pane)
	if err := mux.watchOnce(fd, func() {
		runtime.KeepAlive(pane)
		close(done)
	}); err != nil {
		t.Fatal(err)
	}
	return ref
}

func TestEpollReleasesPaneAfterExit(t *testing.T) {
	mux := sharedEpollMux()
	if mux == nil {
		t.Skip("The kernel does not provide epoll.")
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	done := make(chan struct{})
	ref := watchPaneExit(t, mux, int(r.Fd()), done)
	_ = w.Close()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("The exit callback did not run.")
	}
	for range 5 {
		runtime.GC()
		if ref.Value() == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("The idle epoll loop still holds the pane after the exit callback.")
}
