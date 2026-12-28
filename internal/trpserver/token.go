package trpserver

import (
	"errors"
	"io/fs"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/session"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/trplink"
	"github.com/Gaurav-Gosain/tuios/internal/trptoken"
)

type tokenAuth struct {
	store *trptoken.Store
	logf  func(format string, args ...any)
}

func (a tokenAuth) AuthorizeToken(tok []byte, remote net.Addr) (session.Principal, error) {
	rec, err := a.store.Check(string(tok), time.Now())
	if err != nil {
		a.logf("trp: refused an agent token from %s: %v", remote, err)
		return session.Principal{}, session.ErrTokenRefused
	}
	return session.Principal{Token: rec.ID, Scopes: rec.Scopes(), Comment: rec.Label}, nil
}

type tokenScope struct {
	id        string
	grants    []string
	streams   []string
	sessionID string
	panes     []string
	ports     []uint16
	limited   bool
}

func scopeOf(p session.Principal) *tokenScope {
	if p.Token == "" {
		return nil
	}
	ts := &tokenScope{id: p.Token}
	for _, s := range p.Scopes {
		kind, val, ok := strings.Cut(s, ":")
		switch {
		case !ok:
			ts.grants = append(ts.grants, s)
		case kind == "stream":
			ts.streams = append(ts.streams, val)
		case kind == "session":
			ts.sessionID = val
		case kind == "pane":
			ts.panes = append(ts.panes, val)
		case kind == "port":
			ts.limited = true
			if n, err := strconv.ParseUint(val, 10, 16); err == nil && n > 0 {
				ts.ports = append(ts.ports, uint16(n))
			}
		}
	}
	return ts
}

func (ts *tokenScope) streamRefusal(fam frame.Family) string {
	if ts == nil {
		return ""
	}
	need := ""
	switch fam {
	case frame.FamilyAttach, frame.FamilyInput:
		need = trptoken.StreamAttach
	case frame.FamilyTransfer:
		need = trptoken.StreamTransfer
	case frame.FamilyForward:
		need = trptoken.StreamForward
	default:
		return trplink.ReasonTokenFamily + fam.String()
	}
	if !slices.Contains(ts.streams, need) {
		return trplink.ReasonTokenStream + need
	}
	return ""
}

func (ts *tokenScope) portRefusal(port uint16) string {
	switch {
	case ts == nil:
		return ""
	case ts.limited:
		if slices.Contains(ts.ports, port) {
			return ""
		}
	case slices.Contains(ts.grants, config.PaneGrantAdmin):
		return ""
	}
	return trplink.ReasonTokenPort + strconv.Itoa(int(port))
}

var errRestrict = errors.New(trplink.ReasonTokenGrants + ", so the server refused the request")

func (ts *tokenScope) restrict(d *daemonConn) error {
	if ts == nil {
		return nil
	}
	grants := ts.grants
	if len(grants) == 0 {
		grants = []string{"none"}
	}
	params, err := jsonx.Marshal(map[string]any{"grants": grants, "session": ts.sessionID, "panes": ts.panes, "label": ts.id})
	if err != nil {
		return err
	}
	if err := d.request("restrict-to-grants", params); err != nil {
		return err
	}
	line, err := d.readLine()
	if err != nil {
		return err
	}
	var r verbReply
	if jsonx.Unmarshal(line, &r) != nil || len(r.Result) == 0 || string(r.Result) == "null" || (len(r.Error) > 0 && string(r.Error) != "null") {
		return errRestrict
	}
	return nil
}

func (cs *clientSession) dial() (*daemonConn, error) {
	d, err := cs.q.dial(cs.s.cfg.SocketPath)
	if err != nil {
		return nil, err
	}
	if err := cs.token.restrict(d); err != nil {
		d.close()
		cs.s.cfg.Logf("trp: agent token %s: %v", cs.token.id, err)
		return nil, errRestrict
	}
	return d, nil
}

func (s *Server) watchToken(lc *linkConn, id session.SessionID, ts *tokenScope) {
	t := time.NewTicker(s.tokenEvery)
	defer t.Stop()
	for {
		select {
		case <-lc.ctx.Done():
			return
		case <-t.C:
		}
		if _, err := s.tokens.Live(ts.id, time.Now()); err != nil {
			s.cfg.Logf("trp: agent token %s no longer works (%v): the session ends", ts.id, err)
			s.mu.Lock()
			cs := s.sessions[id]
			delete(s.sessions, id)
			s.mu.Unlock()
			_ = lc.c.CloseWithError(session.CodeNotAuthorized, "the agent token was revoked or expired")
			if cs != nil {
				cs.end()
			}
			return
		}
	}
}

const keyReadTries = 5

func (s *Server) watchKey(lc *linkConn, id session.SessionID, cs *clientSession) {
	t := time.NewTicker(s.tokenEvery)
	defer t.Stop()
	var (
		lastInfo  fs.FileInfo
		lastCtime int64
		unread    int
	)
	for {
		select {
		case <-lc.ctx.Done():
			return
		case <-t.C:
		}
		var info fs.FileInfo
		var ctime int64
		if s.authPath != "" {
			if fi, err := os.Stat(s.authPath); err == nil {
				info, ctime = fi, fileCtimeNano(fi)
				if lastInfo != nil && os.SameFile(lastInfo, fi) && fi.Size() == lastInfo.Size() && fi.ModTime().Equal(lastInfo.ModTime()) && fi.Mode() == lastInfo.Mode() && ctime == lastCtime && time.Since(fi.ModTime()) >= 2*time.Second {
					continue
				}
			}
		}
		p, err := s.scfg.Authorizer.Authorize(cs.principal.Key, lc.c.RemoteAddr())
		if err == nil && samePrincipal(cs.principal, p) {
			lastInfo, lastCtime, unread = info, ctime, 0
			continue
		}
		if errors.Is(err, session.ErrKeysUnreadable) {
			lastInfo = nil
			if unread++; unread < keyReadTries {
				continue
			}
		}
		s.cfg.Logf("trp: the authorized_keys line of key %s changed or went away: the session ends", cs.principal.Fingerprint)
		s.mu.Lock()
		if s.sessions[id] == cs {
			delete(s.sessions, id)
		}
		s.mu.Unlock()
		_ = lc.c.CloseWithError(session.CodeNotAuthorized, "the authorized_keys line of this key changed")
		cs.end()
		return
	}
}
