package trpserver

import (
	"context"
	"net"

	"tuios.dev/trp/session"
	"tuios.dev/trp/transport"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
	tuiosession "github.com/Gaurav-Gosain/tuios/internal/session"
)

func (cs *clientSession) serveLink(lc *linkConn, st transport.Stream) {
	stop := context.AfterFunc(lc.ctx, func() { st.Abort(session.CodeOK) })
	defer stop()
	cs.s.cfg.Logf("trp: a host link opened")
	err := federation.ServeProxyFor(st, st, func(open federation.StreamOpen) (net.Conn, error) {
		return tuiosession.DialForLink(cs.s.cfg.SocketPath, open, "")
	})
	if err != nil && lc.ctx.Err() == nil {
		cs.s.cfg.Logf("trp: a host link ended: %v", err)
	} else {
		cs.s.cfg.Logf("trp: a host link ended")
	}
	_ = st.Close()
}
