package trpserver

import (
	"context"
	"io"
	"net"
	"path"
	"strings"

	"golang.org/x/crypto/ssh"
	"tuios.dev/trp/frame"
	"tuios.dev/trp/session"
	"tuios.dev/trp/transport"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	tuiosession "github.com/Gaurav-Gosain/tuios/internal/session"
)

type linkAuth struct {
	keys *session.AuthorizedKeys
	logf func(format string, args ...any)
}

func (a linkAuth) Authorize(key ssh.PublicKey, remote net.Addr) (session.Principal, error) {
	p, err := a.keys.Authorize(key, remote)
	if err != nil || p.Command == "" {
		return p, err
	}
	if _, ok := linkCommand(p.Command); !ok {
		a.logf("trp: refused key %s from %s: its authorized_keys command is not tuios stdio-proxy", p.Fingerprint, remote)
		return session.Principal{}, session.ErrNotAuthorized
	}
	return p, nil
}

func linkCommand(cmd string) (string, bool) {
	f := strings.Fields(cmd)
	i := -1
	for j, w := range f {
		if w == "stdio-proxy" {
			i = j
			break
		}
	}
	if i < 1 || path.Base(f[i-1]) != "tuios" {
		return "", false
	}
	rest := f[i+1:]
	var name string
	switch {
	case len(rest) == 0:
		return "", true
	case len(rest) == 2 && rest[0] == "--as":
		name = rest[1]
	case len(rest) == 1 && strings.HasPrefix(rest[0], "--as="):
		name = strings.TrimPrefix(rest[0], "--as=")
	default:
		return "", false
	}
	if tuiosession.ValidLinkPeerName(name) != nil {
		return "", false
	}
	return name, true
}

func (cs *clientSession) linkRefusal(fam frame.Family) string {
	if !cs.linkOnly || fam == frame.FamilyLink || fam == frame.FamilyLinkBulk {
		return ""
	}
	return "this key may open host link streams only"
}

func (cs *clientSession) serveLink(lc *linkConn, open session.StreamOpen, st transport.Stream) {
	var lo federation.StreamOpen
	if len(open.Link) > 0 {
		if err := jsonx.Unmarshal(open.Link, &lo); err != nil {
			refuse(st, session.CodeProtocol, "the link field of the stream is not JSON")
			return
		}
	}
	lo.Bulk = frame.Family(open.Family) == frame.FamilyLinkBulk
	if !cs.q.takeConn() {
		refuse(st, session.CodeNotAllowed, errTooManyConns.Error())
		return
	}
	defer cs.q.giveConn()
	conn, err := tuiosession.DialForLink(cs.s.cfg.SocketPath, lo, cs.linkPeer)
	if err != nil {
		refuse(st, session.CodeNotAllowed, err.Error())
		return
	}
	ok := session.ErrorMsg{Code: session.CodeOK}
	if err := frame.NewWriter(st).WriteFrame(frame.TypeError, ok.Append(nil)); err != nil {
		_ = conn.Close()
		st.Abort(session.CodeOK)
		return
	}
	stop := context.AfterFunc(lc.ctx, func() {
		_ = conn.Close()
		st.Abort(session.CodeOK)
	})
	defer stop()
	relayLink(st, conn, lo.HalfClose)
}

func relayLink(st transport.Stream, conn net.Conn, halfClose bool) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, err := io.Copy(conn, st)
		if err == nil && !halfClose {
			if n, ok := conn.(federation.PurposeCloser); ok {
				n.NoteClosedOnPurpose()
			}
		}
		if cw, ok := conn.(interface{ CloseWrite() error }); ok && err == nil {
			_ = cw.CloseWrite()
			return
		}
		_ = conn.Close()
	}()
	_, err := io.Copy(st, conn)
	if err == nil {
		_ = st.CloseWrite()
	} else {
		st.Abort(session.CodeOK)
	}
	<-done
	_ = conn.Close()
	_ = st.Close()
}
