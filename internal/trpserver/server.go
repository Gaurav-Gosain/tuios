// Package trpserver serves a tuios daemon over TRP, the tuios remote
// protocol. It accepts TRP connections, checks the SSH key of each client
// against authorized_keys, and carries the work of the client to the daemon
// on its local socket: JSON verbs, events, the attach of a full client with
// pane output and input on their own streams, and file transfers on the
// paced bulk lane.
//
// TRP is experimental. The server runs only when the person starts it with
// tuios server --listen.
package trpserver

import (
	"context"
	"crypto/ed25519"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/msg"
	"tuios.dev/trp/session"
	"tuios.dev/trp/transport"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/testknob"
	"github.com/Gaurav-Gosain/tuios/internal/trpinfo"
	"github.com/Gaurav-Gosain/tuios/internal/trptoken"
)

// Config sets up a Server.
type Config struct {
	// Listen is the address to listen on, such as ":7878".
	Listen string
	// AuthorizedKeys is the authorized_keys file of the keys that may
	// connect. Empty means ~/.ssh/authorized_keys.
	AuthorizedKeys string
	// SocketPath is the socket of the daemon to serve.
	SocketPath string
	// Logf, when set, gets one line for each connection and each failure.
	Logf func(format string, args ...any)
	// DetachGrace is how long the server keeps the state of a session after
	// its connection is lost, for a resume. Zero means 10 minutes.
	DetachGrace time.Duration
	// Tokens is the store of the agent tokens the server takes. Nil means
	// the store of this user, which tuios server token manages.
	Tokens *trptoken.Store
}

// Server serves one daemon over TRP.
type Server struct {
	cfg      Config
	id       *transport.Identity
	ln       *transport.Listener
	scfg     *session.ServerConfig
	interval time.Duration

	tokens     *trptoken.Store
	tokenEvery time.Duration

	mu       sync.Mutex
	sessions map[session.SessionID]*clientSession
}

const (
	keyFile   = "server_key"
	tokenFile = "token_key"
)

// New loads the server key, or makes it on the first run, and listens.
func New(cfg Config) (*Server, error) {
	if cfg.DetachGrace == 0 {
		cfg.DetachGrace = 10 * time.Minute
	}
	if cfg.Logf == nil {
		cfg.Logf = func(string, ...any) {}
	}
	seed, err := trpinfo.Secret(keyFile, ed25519.SeedSize)
	if err != nil {
		return nil, errfmt.Errorf("cannot read the server key: %w", err)
	}
	id, err := transport.NewIdentity(ed25519.NewKeyFromSeed(seed))
	if err != nil {
		return nil, err
	}
	tk, err := trpinfo.Secret(tokenFile, len(session.TokenKey{}))
	if err != nil {
		return nil, errfmt.Errorf("cannot read the resume token key: %w", err)
	}
	var tokenKey session.TokenKey
	copy(tokenKey[:], tk)
	auth := &session.AuthorizedKeys{Path: cfg.AuthorizedKeys}
	if auth.Path == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		auth.Path = filepath.Join(home, ".ssh", "authorized_keys")
	}
	ln, err := transport.Listen(cfg.Listen, id, transport.ListenOptions{})
	if err != nil {
		return nil, err
	}
	s := &Server{
		cfg:      cfg,
		id:       id,
		ln:       ln,
		interval: testknob.Millis("trp_beat"),
		sessions: map[session.SessionID]*clientSession{},
		tokens:   cfg.Tokens,
	}
	if s.tokens == nil {
		s.tokens = trptoken.Open()
	}
	s.tokenEvery = time.Second
	s.scfg = &session.ServerConfig{Authorizer: auth, Tokens: tokenAuth{store: s.tokens, logf: cfg.Logf}, TokenKey: &tokenKey, EarlyVerbs: map[string]bool{}, Caps: session.CapStateSync, Holds: s.holds}
	return s, nil
}

// Addr is the address the server listens on, over UDP and TCP.
func (s *Server) Addr() net.Addr { return s.ln.Addr() }

// Pin is the pin of the server key. A client checks it on every connection.
func (s *Server) Pin() transport.Pin { return s.id.Pin() }

// Info is the record of the server for trpinfo.
func (s *Server) Info() trpinfo.Info {
	port := 0
	if _, p, err := net.SplitHostPort(s.Addr().String()); err == nil {
		port, _ = strconv.Atoi(p)
	}
	return trpinfo.Info{Pin: s.Pin().String(), Addr: s.Addr().String(), Port: port, PID: os.Getpid()}
}

// Serve accepts connections until ctx ends. It then closes the listener and
// every connection.
func (s *Server) Serve(ctx context.Context) error {
	go s.reap(ctx)
	if s.tokens != nil {
		go s.reapTokens(ctx)
	}
	defer func() {
		s.mu.Lock()
		var conns []transport.Conn
		for _, cs := range s.sessions {
			cs.mu.Lock()
			if cs.current != nil {
				conns = append(conns, cs.current.c)
			}
			cs.mu.Unlock()
		}
		s.mu.Unlock()
		for _, c := range conns {
			_ = c.CloseWithError(session.CodeOK, "the server stopped")
		}
		_ = s.ln.Shutdown()
		s.mu.Lock()
		for _, cs := range s.sessions {
			cs.end()
		}
		s.mu.Unlock()
	}()
	for {
		c, err := s.ln.Accept(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		go s.serveConn(ctx, c)
	}
}

func (s *Server) reap(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		s.mu.Lock()
		for id, cs := range s.sessions {
			if cs.idleSince(time.Now()) > s.cfg.DetachGrace {
				cs.end()
				delete(s.sessions, id)
			}
		}
		s.mu.Unlock()
	}
}

func (s *Server) holds(id session.SessionID, p session.Principal) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	cs := s.sessions[id]
	if cs == nil || (cs.token == nil) != (p.Token == "") {
		return false
	}
	cs.mu.Lock()
	if !cs.lost.IsZero() {
		cs.lost = time.Now()
	}
	cs.mu.Unlock()
	return true
}

func (s *Server) session(ss *session.ServerSession) *clientSession {
	s.mu.Lock()
	defer s.mu.Unlock()
	cs := s.sessions[ss.ID]
	if cs == nil || (cs.token == nil) != (ss.Principal.Token == "") {
		if cs != nil {
			go cs.end()
		}
		cs = newClientSession(s, ss.Principal)
		s.sessions[ss.ID] = cs
	}
	return cs
}

func (s *Server) serveConn(ctx context.Context, c transport.Conn) {
	ss, err := session.Accept(ctx, c, s.scfg)
	if err != nil {
		s.cfg.Logf("trp: refused %s: %v", c.RemoteAddr(), err)
		return
	}
	cs := s.session(ss)
	how := "new"
	if ss.Resumed {
		how = "resumed"
	}
	s.cfg.Logf("trp: %s session from %s, key %s, over %s", how, c.RemoteAddr(), ss.Principal.Fingerprint, c.Kind())
	if cs.token != nil {
		s.cfg.Logf("trp: agent token %s (%s) has scopes %s", cs.token.id, ss.Principal.Comment, strings.Join(ss.Principal.Scopes, " "))
	}
	ctl := session.ServerControl(ss, s.interval)
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-ctl.Done():
		case <-c.Context().Done():
		case <-cctx.Done():
		}
		cancel()
		_ = c.CloseWithError(session.CodeOK, "")
	}()
	lc := &linkConn{c: c, ctx: cctx, ctl: ctl, pacer: session.NewPacer(c.RTTStats), panes: paneSeqs(ss.Panes), stateSync: ss.Caps&session.CapStateSync != 0}
	cs.connected(lc)
	defer cs.disconnected(lc)
	if cs.token != nil {
		go s.watchToken(lc, ss.ID, cs.token)
	}
	go s.acceptStreams(lc, cs)
	if lc.stateSync {
		go readDatagrams(lc, cs)
	}
	for {
		f, err := ctl.Recv(cctx)
		if err != nil {
			return
		}
		if f.Type != frame.TypeVerb {
			continue
		}
		var v msg.Verb
		if err := v.Unmarshal(f.Body); err != nil {
			_ = c.CloseWithError(session.CodeProtocol, "malformed verb")
			return
		}
		go cs.verb(lc, &v)
	}
}

func paneSeqs(ps []session.PaneSeq) map[string]uint64 {
	m := make(map[string]uint64, len(ps))
	for _, p := range ps {
		m[p.Pane] = p.Seq
	}
	return m
}

func (s *Server) acceptStreams(lc *linkConn, cs *clientSession) {
	for {
		open, st, err := session.AcceptStream(lc.ctx, lc.c)
		if err != nil {
			return
		}
		if why := cs.token.streamRefusal(frame.Family(open.Family)); why != "" {
			s.cfg.Logf("trp: agent token %s refused a stream: %s", cs.token.id, why)
			refuse(st, session.CodeNotAuthorized, why)
			continue
		}
		switch frame.Family(open.Family) {
		case frame.FamilyAttach:
			go cs.serveAttach(lc, open.Transfer, st)
		case frame.FamilyInput:
			go cs.serveInput(lc, open.Transfer, open.Pane, st)
		case frame.FamilyTransfer:
			go cs.receiveFile(lc, open.Transfer, st)
		case frame.FamilyDaemon:
			go cs.serveDaemon(lc, st)
		default:
			refuse(st, session.CodeNotAllowed, "the server does not take a stream of family "+frame.Family(open.Family).String()+" from a client")
		}
	}
}

func readDatagrams(lc *linkConn, cs *clientSession) {
	for {
		b, err := lc.c.ReceiveDatagram(lc.ctx)
		if err != nil {
			return
		}
		for len(b) > 0 {
			f, rest, err := frame.Parse(b)
			if err != nil {
				break
			}
			b = rest
			if f.Type != frame.TypePaneStateAck {
				continue
			}
			var ack msg.PaneStateAck
			if ack.Unmarshal(f.Body) == nil {
				cs.ackState(&ack)
			}
		}
	}
}

func refuse(st transport.Stream, code uint64, why string) {
	e := session.ErrorMsg{Code: code, Message: why}
	_ = frame.NewWriter(st).WriteFrame(frame.TypeError, e.Append(nil))
	_ = st.Close()
}

type linkConn struct {
	c         transport.Conn
	ctx       context.Context
	ctl       *session.Control
	pacer     *session.Pacer
	panes     map[string]uint64
	stateSync bool
}

type clientSession struct {
	s         *Server
	principal session.Principal
	token     *tokenScope
	verbs     *verbPool

	mu       sync.Mutex
	current  *linkConn
	lost     time.Time
	attaches map[uint64]*attachment
	inputs   map[inputKey]*session.InputState
	inputsMu sync.Mutex
}

type inputKey struct {
	attach uint64
	pane   string
}

func newClientSession(s *Server, p session.Principal) *clientSession {
	cs := &clientSession{s: s, principal: p, token: scopeOf(p), attaches: map[uint64]*attachment{}, inputs: map[inputKey]*session.InputState{}}
	cs.verbs = &verbPool{dial: cs.dial}
	return cs
}

func (cs *clientSession) connected(lc *linkConn) {
	cs.mu.Lock()
	old := cs.current
	cs.current = lc
	attaches := make([]*attachment, 0, len(cs.attaches))
	for _, a := range cs.attaches {
		attaches = append(attaches, a)
	}
	cs.mu.Unlock()
	if old != nil {
		_ = old.c.CloseWithError(session.CodeOK, "the session moved to a new connection")
	}
	for _, a := range attaches {
		a.connected(lc)
	}
}

func (cs *clientSession) disconnected(lc *linkConn) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if cs.current == lc {
		cs.current = nil
		cs.lost = time.Now()
	}
}

func (cs *clientSession) idleSince(now time.Time) time.Duration {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if cs.current != nil {
		return 0
	}
	return now.Sub(cs.lost)
}

func (cs *clientSession) end() {
	cs.mu.Lock()
	attaches := make([]*attachment, 0, len(cs.attaches))
	for _, a := range cs.attaches {
		attaches = append(attaches, a)
	}
	cs.mu.Unlock()
	for _, a := range attaches {
		a.close(errors.New("the server ended the session"))
	}
	cs.verbs.close()
}

func (cs *clientSession) inputState(attach uint64, pane string) *session.InputState {
	cs.inputsMu.Lock()
	defer cs.inputsMu.Unlock()
	k := inputKey{attach, pane}
	st := cs.inputs[k]
	if st == nil {
		st = &session.InputState{}
		cs.inputs[k] = st
	}
	return st
}
