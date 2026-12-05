package trpserver

import (
	"context"
	"io"

	"tuios.dev/trp/session"
	"tuios.dev/trp/transport"
)

func (cs *clientSession) serveDaemon(lc *linkConn, st transport.Stream) {
	d, err := dialDaemon(cs.s.cfg.SocketPath)
	if err != nil {
		refuse(st, session.CodeNotAllowed, err.Error())
		return
	}
	stop := context.AfterFunc(lc.ctx, func() {
		_ = d.conn.Close()
		st.Abort(session.CodeOK)
	})
	defer stop()
	go func() {
		_, _ = io.Copy(d.conn, st)
		_ = d.conn.Close()
	}()
	_, _ = io.Copy(st, d.conn)
	_ = d.conn.Close()
	_ = st.Close()
}
