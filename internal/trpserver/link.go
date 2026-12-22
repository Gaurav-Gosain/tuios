package trpserver

import (
	"bufio"
	"context"
	"errors"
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
	"github.com/Gaurav-Gosain/tuios/internal/linkresume"
	tuiosession "github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/trplink"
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

type linkKey struct {
	peer, pair string
}

func linkCommand(cmd string) (linkKey, bool) {
	argv, ok := shellWords(cmd)
	if !ok || len(argv) < 2 || path.Base(argv[0]) != "tuios" || argv[1] != "stdio-proxy" {
		return linkKey{}, false
	}
	var k linkKey
	seen := map[string]bool{}
	for rest := argv[2:]; len(rest) > 0; {
		flag, value, inline := strings.Cut(rest[0], "=")
		rest = rest[1:]
		if !inline {
			if len(rest) == 0 {
				return linkKey{}, false
			}
			value, rest = rest[0], rest[1:]
		}
		if seen[flag] {
			return linkKey{}, false
		}
		seen[flag] = true
		switch flag {
		case "--as":
			k.peer = value
		case "--pair":
			k.pair = value
		default:
			return linkKey{}, false
		}
	}
	if seen["--as"] && tuiosession.ValidLinkPeerName(k.peer) != nil {
		return linkKey{}, false
	}
	if seen["--pair"] && (!seen["--as"] || !validPairID(k.pair)) {
		return linkKey{}, false
	}
	return k, true
}

func validPairID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

func shellWords(s string) ([]string, bool) {
	var (
		words  []string
		cur    strings.Builder
		inWord bool
	)
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == ' ' || c == '\t':
			if inWord {
				words = append(words, cur.String())
				cur.Reset()
				inWord = false
			}
		case c == '\'':
			end := strings.IndexByte(s[i+1:], '\'')
			if end < 0 {
				return nil, false
			}
			cur.WriteString(s[i+1 : i+1+end])
			i += end + 1
			inWord = true
		case c == '"':
			i++
			for ; i < len(s) && s[i] != '"'; i++ {
				switch {
				case s[i] == '$' || s[i] == '`':
					return nil, false
				case s[i] == '\\' && i+1 < len(s) && strings.IndexByte("\"\\", s[i+1]) >= 0:
					i++
				case s[i] == '\\':
					return nil, false
				}
				cur.WriteByte(s[i])
			}
			if i == len(s) {
				return nil, false
			}
			inWord = true
		case c == '\\':
			if i+1 == len(s) || s[i+1] < 0x20 || s[i+1] == 0x7f {
				return nil, false
			}
			i++
			cur.WriteByte(s[i])
			inWord = true
		case c < 0x20 || c == 0x7f || strings.IndexByte("|&;<>()$`*?[]{}~#!", c) >= 0:
			return nil, false
		default:
			cur.WriteByte(c)
			inWord = true
		}
	}
	if inWord {
		words = append(words, cur.String())
	}
	return words, true
}

func linkOnlyCaps(p session.Principal, caps uint64) uint64 {
	if p.Command != "" || p.Token != "" {
		return caps &^ trplink.CapHostAttach
	}
	return caps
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
	var rs resumeOpen
	if len(open.Link) > 0 {
		_ = jsonx.Unmarshal(open.Link, &rs)
	}
	if rs.Resume != "" && !lo.Bulk {
		cs.serveResumable(lo, rs, st)
		return
	}
	if !cs.q.takeConn() {
		refuse(st, session.CodeNotAllowed, errTooManyConns.Error())
		return
	}
	defer cs.q.giveConn()
	conn, err := cs.dialLink(lo)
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
	var out io.Writer = st
	if lo.Bulk {
		out = session.PaceStream(st, lc.pacer)
	}
	relayLink(st, out, conn, lo.HalfClose)
}

func (cs *clientSession) dialLink(lo federation.StreamOpen) (net.Conn, error) {
	return tuiosession.DialForSharedLink(cs.s.cfg.SocketPath, lo, cs.linkPeer, cs.linkPair, cs.linkID)
}

func (cs *clientSession) dialAttach(lc *linkConn, link []byte) (*daemonConn, error) {
	if !lc.hostLink {
		if len(link) > 0 {
			return nil, errNotHostLink
		}
		return cs.dial()
	}
	var lo federation.StreamOpen
	if len(link) > 0 {
		if err := jsonx.Unmarshal(link, &lo); err != nil {
			return nil, errors.New("the link field of the stream is not JSON")
		}
	}
	if !cs.q.takeConn() {
		return nil, errTooManyConns
	}
	conn, err := cs.dialLink(lo)
	if err != nil {
		cs.q.giveConn()
		return nil, err
	}
	return &daemonConn{conn: conn, br: bufio.NewReaderSize(conn, 64<<10), release: cs.q.giveConn}, nil
}

func relayLink(st transport.Stream, out io.Writer, conn net.Conn, halfClose bool) {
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
	_, err := io.Copy(out, conn)
	switch {
	case err != nil:
		st.Abort(session.CodeOK)
	case halfClose:
		_ = st.CloseWrite()
	default:
		_ = st.Close()
	}
	<-done
	_ = conn.Close()
	_ = st.Close()
}

type resumeOpen struct {
	Resume string `json:"resume"`
	Again  bool   `json:"again"`
	Recv   uint64 `json:"recv"`
}

var errLinkGone = errors.New("the server no longer holds this link stream")

var errNotHostLink = errors.New("the link field is only for an attach of a host link")

func writeOK(st transport.Stream) error {
	ok := session.ErrorMsg{Code: session.CodeOK}
	return frame.NewWriter(st).WriteFrame(frame.TypeError, ok.Append(nil))
}

func (cs *clientSession) serveResumable(lo federation.StreamOpen, rs resumeOpen, st transport.Stream) {
	if len(rs.Resume) > 64 {
		refuse(st, session.CodeProtocol, "the link stream id is too long")
		return
	}
	cs.mu.Lock()
	rc := cs.links[rs.Resume]
	cs.mu.Unlock()
	if rs.Again {
		if rc == nil {
			refuse(st, session.CodeNotAllowed, errLinkGone.Error())
			return
		}
		if err := writeOK(st); err != nil {
			st.Abort(session.CodeOK)
			return
		}
		_ = rc.Attach(st, rs.Recv)
		return
	}
	if rc != nil || rs.Recv != 0 {
		refuse(st, session.CodeProtocol, "the link stream id is already in use")
		return
	}
	if !cs.q.takeConn() {
		refuse(st, session.CodeNotAllowed, errTooManyConns.Error())
		return
	}
	defer cs.q.giveConn()
	conn, err := cs.dialLink(lo)
	if err != nil {
		refuse(st, session.CodeNotAllowed, err.Error())
		return
	}
	if err := writeOK(st); err != nil {
		_ = conn.Close()
		st.Abort(session.CodeOK)
		return
	}
	rc = linkresume.New(linkresume.Options{})
	cs.mu.Lock()
	if cs.links == nil {
		cs.links = map[string]*linkresume.Conn{}
	}
	cs.links[rs.Resume] = rc
	ended := cs.ended
	cs.mu.Unlock()
	if ended {
		rc.Fail(errLinkGone)
	}
	defer func() {
		cs.mu.Lock()
		if cs.links[rs.Resume] == rc {
			delete(cs.links, rs.Resume)
		}
		cs.mu.Unlock()
	}()
	_ = rc.Attach(st, 0)
	relayResumable(rc, conn, lo.HalfClose)
}

func relayResumable(rc *linkresume.Conn, conn net.Conn, halfClose bool) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, err := io.Copy(conn, rc)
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
	_, err := io.Copy(rc, conn)
	switch {
	case err != nil && rc.Err() != nil:
	case halfClose:
		_ = rc.CloseWrite()
	default:
		_ = rc.Close()
	}
	<-done
	_ = conn.Close()
	_ = rc.Close()
}
