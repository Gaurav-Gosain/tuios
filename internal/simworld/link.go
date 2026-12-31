//go:build sim

package simworld

import (
	"context"
	"net"
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
)

// Link is the network between a machine and a far one.
type Link struct {
	far   *Machine
	mu    sync.Mutex
	now   *wire
	Dials int
}

// LinkTo makes a network to far. Dial goes into the config of the near daemon.
func LinkTo(far *Machine) *Link { return &Link{far: far} }

// Dial opens the transport of one link.
func (l *Link) Dial(context.Context, federation.Host) (federation.Transport, error) {
	up, down := newStream(), newStream()
	near, remote := &wire{r: down, w: up}, &wire{r: up, w: down}
	l.mu.Lock()
	l.now = near
	l.Dials++
	l.mu.Unlock()
	go func() {
		_ = federation.ServeProxyFor(remote, remote, func(federation.StreamOpen) (net.Conn, error) { return l.far.Dial("") })
		_ = remote.Close()
	}()
	return near, nil
}

// Freeze stops the bytes of the present link in both directions. Nobody gets
// an error, as when a laptop loses its network. A new link works.
func (l *Link) Freeze() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.now.r.freeze()
	l.now.w.freeze()
}

type wire struct{ r, w *stream }

func (w *wire) Read(b []byte) (int, error)  { return w.r.Read(b) }
func (w *wire) Write(b []byte) (int, error) { return w.w.Write(b) }
func (w *wire) Diagnostic() string          { return "" }
func (w *wire) Close() error {
	w.r.close()
	w.w.close()
	return nil
}
