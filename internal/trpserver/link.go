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
		if err := cs.linkPeerAllowed(open.From); err != nil {
			cs.s.cfg.Logf("trp: refused a host link stream: %v", err)
			return nil, err
		}
		return tuiosession.DialForLink(cs.s.cfg.SocketPath, open, cs.peer)
	})
	if err != nil && lc.ctx.Err() == nil {
		cs.s.cfg.Logf("trp: a host link ended: %v", err)
	} else {
		cs.s.cfg.Logf("trp: a host link ended")
	}
	_ = st.Close()
}

// linkPeerAllowed holds a link from a key that its authorized_keys line pins
// to one machine name (command="tuios stdio-proxy --as NAME") to that name.
// The far daemon applies the [hosts.NAME] policy to the link, so a link that
// names itself as another machine must not get that machine's policy.
func (cs *clientSession) linkPeerAllowed(claimed string) error {
	if cs.peer == "" {
		return nil
	}
	if tuiosession.ValidLinkPeerName(cs.peer) != nil {
		return &federation.LinkRefusal{Reason: "The key of this machine names no machine on the host, so the host refuses links over TRP."}
	}
	if claimed != "" && claimed != cs.peer {
		return &federation.LinkRefusal{Reason: "The host lets the key of this machine link only as " + cs.peer + ", and this machine links as " + claimed + "."}
	}
	return nil
}
