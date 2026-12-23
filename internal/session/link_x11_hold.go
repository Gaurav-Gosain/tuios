package session

import (
	"bufio"
	"errors"
	"io"
	"net"
	"strconv"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/daemonsock"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/x11fwd"
)

type x11Hold struct {
	held  *x11fwd.Held
	gen   int
	timer *time.Timer
	over  bool
}

func (d *Daemon) takeX11Hold(peer string) (number, gen int, err error) {
	d.x11HoldsMu.Lock()
	defer d.x11HoldsMu.Unlock()
	h := d.x11Holds[peer]
	if h == nil {
		held, err := x11fwd.Reserve()
		if err != nil {
			return 0, 0, err
		}
		h = &x11Hold{held: held}
		if d.x11Holds == nil {
			d.x11Holds = map[string]*x11Hold{}
		}
		d.x11Holds[peer] = h
	}
	if h.timer != nil {
		h.timer.Stop()
		h.timer = nil
	}
	h.over = false
	h.gen++
	return h.held.Number(), h.gen, nil
}

func (d *Daemon) serveX11Hold(cs *connState, br *bufio.Reader, peer string, gen int, grace time.Duration) {
	d.x11HoldsMu.Lock()
	h := d.x11Holds[peer]
	d.x11HoldsMu.Unlock()
	if h != nil {
		if uc, ok := unixConnOf(cs.conn); ok {
			if err := h.held.Send(uc); err != nil {
				LogBasic("Link %s: could not hand the X display to the proxy: %v", cs.clientID, err)
			}
		}
		_, _ = io.Copy(io.Discard, br)
	}
	d.releaseX11Hold(peer, gen, grace)
}

func (d *Daemon) releaseX11Hold(peer string, gen int, grace time.Duration) {
	d.x11HoldsMu.Lock()
	defer d.x11HoldsMu.Unlock()
	h := d.x11Holds[peer]
	if h == nil || h.gen != gen {
		return
	}
	h.held.Refuse()
	drop := func() {
		d.x11HoldsMu.Lock()
		defer d.x11HoldsMu.Unlock()
		if d.x11Holds[peer] != h || h.gen != gen {
			return
		}
		h.over = true
		d.dropX11HoldLocked(peer, h)
	}
	if grace <= 0 {
		h.over = true
		d.dropX11HoldLocked(peer, h)
		return
	}
	h.timer = time.AfterFunc(grace, drop)
}

func (d *Daemon) dropX11HoldLocked(peer string, h *x11Hold) {
	if !h.over || d.x11DisplayInUse(h.held.Number()) {
		return
	}
	delete(d.x11Holds, peer)
	h.held.Close()
}

func (d *Daemon) dropIdleX11Holds() {
	d.x11HoldsMu.Lock()
	defer d.x11HoldsMu.Unlock()
	for peer, h := range d.x11Holds {
		d.dropX11HoldLocked(peer, h)
	}
}

func (d *Daemon) x11DisplayInUse(number int) bool {
	display := "localhost:" + strconv.Itoa(number) + ".0"
	d.hostedPanesMu.Lock()
	defer d.hostedPanesMu.Unlock()
	for _, hp := range d.hostedPanes {
		if hp.x11Display == display {
			return true
		}
	}
	return false
}

func unixConnOf(c net.Conn) (*net.UnixConn, bool) {
	for range 4 {
		switch v := c.(type) {
		case *net.UnixConn:
			return v, true
		case interface{ NetConn() net.Conn }:
			c = v.NetConn()
		default:
			return nil, false
		}
	}
	return nil, false
}

// LinkX11Reserve asks the daemon at socketPath for the X display it keeps
// for the peer of offer across link drops. It returns the display number,
// the listeners, and release, which ends the loan: the daemon then refuses
// connections to the number until the link comes back, or until the grace is
// over and no hosted pane has the number in its DISPLAY.
func LinkX11Reserve(socketPath string, offer federation.StreamOpen, pinnedPeer, pairID string) (int, []net.Listener, func(), error) {
	id := linkIdentity{peer: offer.From}
	if pinnedPeer != "" {
		id = linkIdentity{peer: pinnedPeer, pinned: true, pair: pairID}
	}
	conn, err := daemonsock.Dial(LinkSocketPath(socketPath))
	if err != nil {
		return 0, nil, nil, err
	}
	params := linkPeerParams(id, "")
	params["x11_hold"] = true
	reply, verr, err := linkHandshake(conn, params)
	switch {
	case err != nil:
	case verr != nil:
		err = errors.New(verr.Message)
	case reply.X11Number <= 0:
		err = errors.New("the tuios daemon on this machine keeps no X display")
	}
	uc, ok := unixConnOf(conn)
	if err == nil && !ok {
		err = errors.New("the tuios daemon socket is not a unix socket")
	}
	var ls []net.Listener
	if err == nil {
		_ = conn.SetReadDeadline(time.Now().Add(linkDialTimeout))
		ls, err = x11fwd.Receive(uc)
		_ = conn.SetReadDeadline(time.Time{})
	}
	if err != nil {
		_ = conn.Close()
		return 0, nil, nil, err
	}
	return reply.X11Number, ls, func() { _ = conn.Close() }, nil
}
