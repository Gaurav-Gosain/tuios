package trpserver

import (
	"fmt"
	"net"
	"strconv"
	"time"

	"tuios.dev/trp/session"
	"tuios.dev/trp/transport"

	tuiosession "github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/trplink"
)

// MaxForwards is how many forwarded connections one session may hold open.
const MaxForwards = 64

func (cs *clientSession) serveForward(st transport.Stream) {
	fc, port, err := session.AcceptForward(st)
	if err != nil {
		st.Abort(session.CodeProtocol)
		return
	}
	if why := cs.token.portRefusal(port); why != "" {
		cs.s.cfg.Logf("trp: agent token %s refused a forward to port %d: %s", cs.token.id, port, why)
		fc.Refuse(session.CodeNotAuthorized, why)
		return
	}
	cs.mu.Lock()
	full := cs.forwards >= MaxForwards
	if !full {
		cs.forwards++
	}
	cs.mu.Unlock()
	if full {
		fc.Refuse(session.CodeNotAllowed, trplink.ReasonForwards)
		return
	}
	defer func() {
		cs.mu.Lock()
		cs.forwards--
		cs.mu.Unlock()
	}()
	c, err := dialLoopback(port)
	if err != nil {
		fc.Refuse(session.CodeNotAllowed, fmt.Sprintf(trplink.ReasonPort+"%d of the server", port))
		return
	}
	if err := fc.Ready(); err != nil {
		_ = c.Close()
		fc.Abort()
		return
	}
	cs.s.cfg.Logf("trp: a forward to port %d opened", port)
	tuiosession.SpliceHalfClose(fc, c)
	cs.s.cfg.Logf("trp: a forward to port %d ended", port)
}

func dialLoopback(port uint16) (net.Conn, error) {
	p := strconv.Itoa(int(port))
	c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", p), 5*time.Second)
	if err == nil {
		return c, nil
	}
	if c6, err6 := net.DialTimeout("tcp", net.JoinHostPort("::1", p), 5*time.Second); err6 == nil {
		return c6, nil
	}
	return nil, err
}
