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
	"crypto/rand"
	"errors"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/msg"
	"tuios.dev/trp/reach"
	"tuios.dev/trp/relay"
	"tuios.dev/trp/session"
	"tuios.dev/trp/transport"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/invisible"
	"github.com/Gaurav-Gosain/tuios/internal/linkresume"
	tuiosession "github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/testknob"
	"github.com/Gaurav-Gosain/tuios/internal/trpinfo"
	"github.com/Gaurav-Gosain/tuios/internal/trplink"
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
	// Hold is how long the server keeps the state of a session after its
	// connection is lost, for a resume. Zero means DefaultHold. A negative
	// value keeps it until the server stops.
	Hold time.Duration
	// Tokens is the store of the agent tokens the server takes. Nil means
	// the store of this user, which tuios server token manages.
	Tokens *trptoken.Store
	// Limits caps what one SSH key may hold. A zero field takes its default.
	Limits Limits
	// Relays are the relays to home on, at most 3. A client that holds a
	// ticket of this server reaches it through them by its node id.
	Relays []reach.Relay
	// Build names the server for the relays' logs.
	Build string
}

// Server serves one daemon over TRP.
type Server struct {
	cfg      Config
	kick     chan struct{}
	id       *transport.Identity
	ln       *transport.Listener
	paths    *reach.PathConn
	scfg     *session.ServerConfig
	interval time.Duration

	tokens     *trptoken.Store
	tokenEvery time.Duration
	authPath   string

	mu       sync.Mutex
	sessions map[session.SessionID]*clientSession
	quotas   map[string]*quota
}

const (
	keyFile   = "server_key"
	tokenFile = "token_key"
	knownFile = "known_addresses"
)

const (
	pendingFloor = 512
	pendingUnit  = 4 << 20
)

func pendingFor(memory int64) int {
	if memory <= 0 {
		return transport.DefaultMaxPending / 2
	}
	return int(min(max(memory/pendingUnit, pendingFloor), transport.DefaultMaxPending))
}

// Key is the server key of this machine. It is made on the first use.
func Key() (ed25519.PrivateKey, error) {
	seed, err := trpinfo.Secret(keyFile, ed25519.SeedSize)
	if err != nil {
		return nil, errfmt.Errorf("cannot read the server key: %w", err)
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

// New loads the server key, or makes it on the first run, and listens.
func New(cfg Config) (*Server, error) {
	if cfg.Hold == 0 {
		cfg.Hold = DefaultHold
	}
	if cfg.Logf == nil {
		cfg.Logf = func(string, ...any) {}
	} else {
		cfg.Logf = invisible.Logf(cfg.Logf)
	}
	cfg.Limits = cfg.Limits.withDefaults()
	key, err := Key()
	if err != nil {
		return nil, err
	}
	id, err := transport.NewIdentity(key)
	if err != nil {
		return nil, err
	}
	tk, err := trpinfo.Secret(tokenFile, len(session.TokenKey{}))
	if err != nil {
		return nil, errfmt.Errorf("cannot read the resume token key: %w", err)
	}
	var tokenKey session.TokenKey
	copy(tokenKey[:], tk)
	auth := &session.AuthorizedKeys{Path: cfg.AuthorizedKeys, Commands: true}
	if auth.Path == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		auth.Path = filepath.Join(home, ".ssh", "authorized_keys")
	}
	ln, err := transport.Listen(cfg.Listen, id, transport.ListenOptions{
		NoQUIC:     testknob.String("trp_no_quic") == "1",
		MaxPending: pendingFor(tuiosession.MachineMemory()),
		KnownPath:  filepath.Join(trpinfo.Dir(), knownFile),
	})
	if err != nil {
		return nil, err
	}
	s := &Server{
		cfg:      cfg,
		kick:     make(chan struct{}, 1),
		id:       id,
		ln:       ln,
		interval: testknob.Millis("trp_beat"),
		sessions: map[session.SessionID]*clientSession{},
		tokens:   cfg.Tokens,
		quotas:   map[string]*quota{},
		authPath: auth.Path,
	}
	if s.tokens == nil {
		s.tokens = trptoken.Open()
	}
	s.tokenEvery = time.Second
	s.scfg = &session.ServerConfig{Authorizer: linkAuth{keys: auth, logf: cfg.Logf}, Tokens: tokenAuth{store: s.tokens, logf: cfg.Logf}, TokenKey: &tokenKey, TokenTTL: resumeTokenTTL, Held: s.holds, Known: func(t session.Token) bool { return auth.Holds(t) || s.tokenLives(t) }, EarlyVerbs: map[string]bool{}, Caps: session.CapStateSync | session.CapOutputAcks | session.CapImageDeflate | linkresume.Cap | trplink.CapHostAttach, CapsFor: linkOnlyCaps, Node: id.Node()}
	if len(cfg.Relays) > 0 {
		if err := s.home(key); err != nil {
			_ = ln.Shutdown()
			return nil, err
		}
	}
	return s, nil
}

func (s *Server) tokenLives(t session.Token) bool {
	recs, err := s.tokens.List(time.Now())
	return err == nil && slices.ContainsFunc(recs, func(r trptoken.Record) bool {
		return t.BoundToPrincipal(session.Principal{Token: r.ID})
	})
}

func (s *Server) home(key ed25519.PrivateKey) error {
	relays := s.cfg.Relays
	if len(relays) > reach.MaxRelays {
		return errfmt.Errorf("a server homes on at most %d relays, and %d are given", reach.MaxRelays, len(relays))
	}
	urls := make([]string, 0, len(relays))
	for _, r := range relays {
		u, err := relay.NormalizeURL(r.URL)
		if err != nil {
			return errfmt.Errorf("the relay URL %q is not valid: %w", r.URL, err)
		}
		const maxRelayURL = 512
		if len(u) > maxRelayURL {
			return errfmt.Errorf("the relay URL has %d bytes after normalization. Use at most %d bytes", len(u), maxRelayURL)
		}
		urls = append(urls, u)
	}
	pc, err := reach.New(reach.Config{Key: key, Home: true, Relays: relays, Build: s.cfg.Build, Logf: s.cfg.Logf})
	if err != nil {
		return err
	}
	if err := s.ln.ServePacket(pc); err != nil {
		_ = pc.Close()
		return err
	}
	s.paths = pc
	s.scfg.Relays = urls
	s.scfg.Caps |= session.CapReach
	s.scfg.RelayTicket = func(client transport.NodeID) []byte {
		return relay.IssueTicket(key, client, time.Now().Add(relay.TicketLifetime))
	}
	return nil
}

// Relays are the relay URLs the server homes on, in their normal form.
func (s *Server) Relays() []string { return s.scfg.Relays }

// Addr is the address the server listens on, over UDP and TCP.
func (s *Server) Addr() net.Addr { return s.ln.Addr() }

// Pin is the pin of the server key. A client checks it on every connection.
func (s *Server) Pin() transport.Pin { return s.id.Pin() }

// Node is the node id of the server key. Welcome carries it.
func (s *Server) Node() transport.NodeID { return s.id.Node() }

// Info is the record of the server for trpinfo.
func (s *Server) Info() trpinfo.Info {
	port := 0
	if _, p, err := net.SplitHostPort(s.Addr().String()); err == nil {
		port, _ = strconv.Atoi(p)
	}
	return trpinfo.Info{Pin: s.Pin().String(), Node: s.Node().String(), Addr: s.Addr().String(), Port: port, PID: os.Getpid()}
}

// Serve accepts connections until ctx ends. It then closes the listener and
// every connection.
func (s *Server) Serve(ctx context.Context) error {
	go s.reap(ctx)
	defer func() {
		_ = s.ln.Shutdown()
		if s.paths != nil {
			_ = s.paths.Close()
		}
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

// DefaultHold is how long the server keeps a session with no connection
// when Config.Hold is zero. A laptop that sleeps for a night resumes.
const DefaultHold = 24 * time.Hour

const resumeTokenTTL = 100 * 365 * 24 * time.Hour

func (s *Server) holds(id session.SessionID, p session.Principal) bool {
	s.mu.Lock()
	cs := s.sessions[id]
	s.mu.Unlock()
	return cs != nil && samePrincipal(cs.principal, p)
}

func samePrincipal(a, b session.Principal) bool {
	return a.Fingerprint == b.Fingerprint && a.Token == b.Token && a.Command == b.Command && slices.Equal(a.Scopes, b.Scopes)
}

func (s *Server) kickReap() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

func (s *Server) reap(ctx context.Context) {
	t := time.NewTimer(time.Hour)
	t.Stop()
	for {
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-s.kick:
		case <-t.C:
		}
		t.Stop()
		if next := s.reapHeld(time.Now()); next > 0 {
			t.Reset(next)
		}
	}
}

func (s *Server) reapHeld(now time.Time) time.Duration {
	var ended []*clientSession
	var next time.Duration
	soonest := func(d time.Duration) {
		if next == 0 || d < next {
			next = d
		}
	}
	s.mu.Lock()
	for id, cs := range s.sessions {
		idle, held := cs.detachedFor(now)
		if !held {
			continue
		}
		if s.cfg.Hold > 0 && idle >= s.cfg.Hold {
			s.cfg.Logf("trp: ended a session of key %s held for %s with no connection", cs.principal.Fingerprint, s.cfg.Hold)
			delete(s.sessions, id)
			ended = append(ended, cs)
			continue
		}
		if cs.token != nil && s.tokens != nil {
			if _, err := s.tokens.Live(cs.token.id, now); err != nil {
				s.cfg.Logf("trp: agent token %s no longer works (%v): its detached session ends", cs.token.id, err)
				delete(s.sessions, id)
				ended = append(ended, cs)
				continue
			}
			soonest(s.tokenEvery)
		}
		if s.cfg.Hold > 0 {
			soonest(s.cfg.Hold - idle)
		}
	}
	s.mu.Unlock()
	for _, cs := range ended {
		cs.end()
	}
	return next
}

func (s *Server) session(ss *session.ServerSession) (*clientSession, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cs := s.sessions[ss.ID]; cs != nil {
		if samePrincipal(cs.principal, ss.Principal) {
			return cs, nil
		}
		go cs.end()
		delete(s.sessions, ss.ID)
	} else if ss.Resumed {
		return nil, errSessionGone
	}
	fp := ss.Principal.Fingerprint
	n := 0
	var oldest session.SessionID
	var oldestIdle time.Duration
	now := time.Now()
	for id, cs := range s.sessions {
		if cs.principal.Fingerprint != fp {
			continue
		}
		n++
		if idle, ok := cs.detachedFor(now); ok && idle >= oldestIdle {
			oldest, oldestIdle = id, idle
		}
	}
	if n >= s.cfg.Limits.MaxSessions {
		cs := s.sessions[oldest]
		if cs == nil || cs.principal.Fingerprint != fp {
			return nil, errTooManySessions
		}
		cs.end()
		delete(s.sessions, oldest)
	}
	q := s.quotas[fp]
	if q == nil {
		q = newQuota(s.cfg.Limits)
		s.quotas[fp] = q
	}
	cs := newClientSession(s, ss.Principal, q)
	s.sessions[ss.ID] = cs
	return cs, nil
}

func (s *Server) serveConn(ctx context.Context, c transport.Conn) {
	ss, err := session.Accept(ctx, c, s.scfg)
	if err != nil {
		s.cfg.Logf("trp: refused %s: %v", c.RemoteAddr(), err)
		return
	}
	cs, err := s.session(ss)
	if err != nil {
		s.cfg.Logf("trp: refused a session for key %s from %s: %v", ss.Principal.Fingerprint, c.RemoteAddr(), err)
		_ = c.CloseWithError(session.CodeNotAllowed, err.Error())
		return
	}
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
	lc := &linkConn{c: c, ctx: cctx, ctl: ctl, pacer: session.PacerFor(c), panes: paneSeqs(ss.Panes), stateSync: ss.Caps&session.CapStateSync != 0, outputAcks: ss.Caps&session.CapOutputAcks != 0, deflate: ss.Caps&session.CapImageDeflate != 0, hostLink: ss.Caps&trplink.CapHostAttach != 0}
	cs.connected(lc)
	defer cs.disconnected(lc)
	if cs.token != nil {
		go s.watchToken(lc, ss.ID, cs.token)
	} else {
		go s.watchKey(lc, ss.ID, cs)
	}
	go s.acceptStreams(lc, cs)
	if lc.stateSync {
		go readDatagrams(lc, cs)
	}
	defer func() {
		if ctx.Err() == nil {
			s.cfg.Logf("trp: the connection from %s over %s ended: %v", c.RemoteAddr(), c.Kind(), connEnd(ctl, c))
		}
	}()
	var meet meeting
	defer meet.end()
	for {
		f, err := ctl.Recv(cctx)
		if err != nil {
			return
		}
		if f.Type == frame.TypePaths && ss.Caps&session.CapReach != 0 {
			if err := meet.paths(cctx, s.paths, lc, f.Body); err != nil {
				_ = c.CloseWithError(session.CodeProtocol, "malformed paths")
				return
			}
			continue
		}
		if f.Type != frame.TypeVerb {
			continue
		}
		var v msg.Verb
		if err := v.Unmarshal(f.Body); err != nil {
			_ = c.CloseWithError(session.CodeProtocol, "malformed verb")
			return
		}
		if !cs.q.takeVerb() {
			res := msg.VerbResult{ID: v.ID, Error: errTooManyVerbs.Error()}
			_ = ctl.Send(frame.TypeVerbResult, res.AppendProto(nil))
			continue
		}
		go func() {
			defer cs.q.giveVerb()
			cs.verb(lc, &v)
		}()
	}
}

func connEnd(ctl *session.Control, c transport.Conn) error {
	if err := transport.Cause(c); err != nil {
		return err
	}
	if err := ctl.Err(); err != nil {
		return err
	}
	return errors.New("no cause was given")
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
		if why := cs.linkRefusal(frame.Family(open.Family)); why != "" {
			refuse(st, session.CodeNotAuthorized, why)
			continue
		}
		switch frame.Family(open.Family) {
		case frame.FamilyAttach:
			go cs.serveAttach(lc, open, st)
		case frame.FamilyInput:
			go cs.serveInput(lc, open, st)
		case frame.FamilyForward:
			go cs.serveForward(st)
		case frame.FamilyTransfer:
			go cs.receiveFile(lc, open.Transfer, st)
		case frame.FamilyDaemon:
			go cs.serveDaemon(lc, st)
		case frame.FamilyLink, frame.FamilyLinkBulk:
			go cs.serveLink(lc, open, st)
		default:
			refuse(st, session.CodeNotAllowed, trplink.ReasonFamily+frame.Family(open.Family).String()+" from a client")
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
	c          transport.Conn
	ctx        context.Context
	ctl        *session.Control
	pacer      *session.Pacer
	panes      map[string]uint64
	stateSync  bool
	outputAcks bool
	deflate    bool
	hostLink   bool
}

type clientSession struct {
	s         *Server
	principal session.Principal
	token     *tokenScope
	linkOnly  bool
	linkPeer  string
	linkPair  string
	linkID    string
	q         *quota
	verbs     *verbPool

	mu       sync.Mutex
	current  *linkConn
	lost     time.Time
	attaches map[uint64]*attachment
	inputs   map[inputKey]*inputEntry
	inputsMu sync.Mutex
	sends    imageSends
	forwards int
	links    map[string]*linkresume.Conn
	ended    bool
}

const maxInputStates = 4096

type inputKey struct {
	attach uint64
	pane   string
}

type inputEntry struct {
	session.InputState
	closed bool
}

func newClientSession(s *Server, p session.Principal, q *quota) *clientSession {
	cs := &clientSession{s: s, principal: p, token: scopeOf(p), linkID: rand.Text(), q: q, attaches: map[uint64]*attachment{}, inputs: map[inputKey]*inputEntry{}}
	if p.Command != "" {
		k, _ := linkCommand(p.Command)
		cs.linkPeer, cs.linkPair = k.peer, k.pair
		cs.linkOnly = true
	}
	cs.verbs = newVerbPool(cs.dial)
	q.addPool(cs.verbs)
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
	if cs.current != lc {
		cs.mu.Unlock()
		return
	}
	cs.current = nil
	cs.lost = time.Now()
	attaches := make([]*attachment, 0, len(cs.attaches))
	for _, a := range cs.attaches {
		attaches = append(attaches, a)
	}
	cs.mu.Unlock()
	for _, a := range attaches {
		a.disconnected(lc)
	}
	cs.s.kickReap()
}

func (cs *clientSession) detachedFor(now time.Time) (time.Duration, bool) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if cs.current != nil {
		return 0, false
	}
	return now.Sub(cs.lost), true
}

func (cs *clientSession) end() {
	cs.mu.Lock()
	attaches := make([]*attachment, 0, len(cs.attaches))
	for _, a := range cs.attaches {
		attaches = append(attaches, a)
	}
	links := make([]*linkresume.Conn, 0, len(cs.links))
	for _, rc := range cs.links {
		links = append(links, rc)
	}
	cs.ended = true
	cs.mu.Unlock()
	for _, rc := range links {
		rc.Fail(errLinkGone)
	}
	for _, a := range attaches {
		a.close(errors.New(trplink.ReasonSessionEnd))
	}
	cs.verbs.close()
	cs.q.removePool(cs.verbs)
}

func (cs *clientSession) inputState(attach uint64, pane string) *session.InputState {
	cs.mu.Lock()
	live := maps.Clone(cs.attaches)
	cs.mu.Unlock()
	cs.inputsMu.Lock()
	defer cs.inputsMu.Unlock()
	k := inputKey{attach, pane}
	st := cs.inputs[k]
	if st == nil {
		if len(cs.inputs) >= maxInputStates {
			maps.DeleteFunc(cs.inputs, func(k inputKey, st *inputEntry) bool { return st.closed || live[k.attach] == nil })
		}
		if len(cs.inputs) >= maxInputStates {
			return nil
		}
		st = &inputEntry{}
		cs.inputs[k] = st
	}
	st.closed = false
	return &st.InputState
}

func (cs *clientSession) inputApplied(attach uint64, pane string) uint64 {
	cs.inputsMu.Lock()
	st := cs.inputs[inputKey{attach, pane}]
	cs.inputsMu.Unlock()
	if st == nil {
		return 0
	}
	return st.Applied()
}

func (cs *clientSession) paneClosed(attach uint64, pane string) {
	cs.inputsMu.Lock()
	defer cs.inputsMu.Unlock()
	if st := cs.inputs[inputKey{attach, pane}]; st != nil {
		st.closed = true
	}
}
