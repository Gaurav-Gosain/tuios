package session

import (
	"context"
	"errors"
	"io"
	"sync"
	"testing"

	"tuios.dev/vt"
)

// TestAPaneClosedDuringARebuildClosesTheNewTerminal closes a pane while its
// terminal is replaced after a fault. The two must not race, and the pane
// must end with a closed terminal, whichever comes first.
func TestAPaneClosedDuringARebuildClosesTheNewTerminal(t *testing.T) {
	_, sess := newTestDaemonSession(t)
	for range 200 {
		ctx, cancel := context.WithCancel(context.Background())
		p := &PTY{
			ID: "pty-rebuild-1", ctx: ctx, cancel: cancel, terminal: vt.NewWithScrollback(80, 24, 100),
			subscribers: map[string]*ptySubscriber{}, vtWriteChan: make(chan vtChunk, 8), vtDone: make(chan struct{}), respWake: make(chan struct{}, 1),
		}
		p.home.Store(sess)
		var wg sync.WaitGroup
		wg.Go(func() { p.rebuildTerminal(80, 24, 1) })
		wg.Go(func() { _ = p.Close() })
		wg.Wait()
		if _, err := p.terminal.Write([]byte("x")); !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("the closed pane has an open terminal: a write gave %v", err)
		}
	}
}
