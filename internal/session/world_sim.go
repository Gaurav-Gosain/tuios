//go:build sim

package session

import (
	"net"
	"sync"
)

// WorldPeer is a connection of a simulated world. Pane is the window id of
// the pane that the caller runs in, or "" for the person.
type WorldPeer interface {
	Pane() string
}

// StartInWorld starts the daemon on l, with no socket file, no signals and no
// watch of the kernel. A simulated world calls it inside a synctest bubble, so
// nothing it starts may block in the kernel.
func (d *Daemon) StartInWorld(l net.Listener) {
	place := peerPlacer(func(cs *connState) (bool, string) {
		p, ok := cs.conn.(WorldPeer)
		if !ok || p.Pane() == "" {
			return false, ""
		}
		return true, p.Pane()
	})
	d.approvalPeer.Store(&place)
	d.listener = l
	d.loadStores(nil)
	d.serveWorld()
}

// WorldStateDir makes dir the folder of the saved state, and returns what
// puts the old one back.
func WorldStateDir(dir string) func() {
	prev, _ := resurrectionDirOverride.Swap(dir).(string)
	return func() { resurrectionDirOverride.Store(prev) }
}

// WorldKernelOff turns off the shared epoll loop, whose goroutine waits in the
// kernel and would keep the virtual clock from moving.
func WorldKernelOff() { worldKernelOff.Do(stopSharedMux) }

var worldKernelOff sync.Once
