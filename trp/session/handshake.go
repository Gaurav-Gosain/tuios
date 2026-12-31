package session

import (
	"context"
	"errors"
	"os"
	"slices"
	"time"

	"golang.org/x/crypto/ssh"
	"tuios.dev/trp/frame"
	"tuios.dev/trp/transport"
)

// Version is the session protocol version a Hello carries.
const Version = 1

// HandshakeTimeout bounds a server's wait for a client's StreamOpen and
// Hello.
const HandshakeTimeout = 10 * time.Second

// AuthTimeout bounds the whole handshake on a server, key proof included. It
// is long enough for an ssh-agent confirm prompt (ssh-add -c) or the touch of
// a hardware key. A client that does not answer in time gets a closed
// connection with CodeTimeout, never a silent hang.
const AuthTimeout = 60 * time.Second

// PreAuthTimeout bounds a server's wait from Hello to the first Auth. It
// leaves time for an ssh-agent confirm prompt on the first key, and frees
// the slot of a peer that never tries a key sooner than AuthTimeout would.
const PreAuthTimeout = 30 * time.Second

// MaxEarlyVerbs is the most Verb frames a server reads before Auth. One more
// closes the connection with the code PROTOCOL.
const MaxEarlyVerbs = 16

// DefaultEarlyVerbs are the verbs a server answers before the key proof when
// ServerConfig.EarlyVerbs is nil. None of them reveals session data: no pane
// content, no window list, no mail.
var DefaultEarlyVerbs = map[string]bool{
	"version":    true,
	"list-verbs": true,
	"ping":       true,
}

const maxAuthTries = 8

// Error codes of an ErrorMsg and of a connection close.
const (
	CodeOK            = 0
	CodeProtocol      = 1
	CodeNotAuthorized = 2
	CodeTimeout       = 3
	CodeNotAllowed    = 4
)

var (
	// ErrProtocol reports a peer that broke the session rules.
	ErrProtocol = errors.New("trp: the peer broke the session protocol")
	// ErrRefused reports a server that accepted none of the client's keys.
	ErrRefused = errors.New("trp: the server accepted none of the keys")
)

const errNotEarly = "this verb is not allowed before authentication"

// EarlyFunc answers a verb that came before the client proved its key or its
// agent token. The resume token is valid, but the frames may be a replay of
// 0-RTT data, so the verb must not change anything. It gets no principal and
// no scopes, so an early verb must not depend on them: answer only what any
// client of the server may know.
type EarlyFunc func(ctx context.Context, tok Token, v *Verb) ([]byte, error)

// CapStateSync is the caps bit of screen state: the client takes PaneState
// for a pane that falls behind (section 7.3 of the spec). A server turns it
// on in Welcome only when the client asked for it in Hello.
const CapStateSync = 1

// CapReach is the caps bit of direct paths: with it in Hello and in Welcome, each
// peer may send Paths on the control stream after Welcome (section 4.4).
const CapReach = 2

// CapOutputAcks is the caps bit of input acks on the pane output: the server
// may put an InputAck on the pane-output stream, just before the output that
// follows the input (section 7.4). The ack and the echo then go in one packet.
const CapOutputAcks = 4

// CapImageDeflate is the caps bit of compressed images: the server may send the
// bytes of an rgb or rgba image compressed with deflate, with ImageBegin.encoding
// "deflate" (section 8). The hash stays the hash of the decoded image.
const CapImageDeflate = 8

// ServerConfig sets how a server accepts sessions.
type ServerConfig struct {
	Authorizer Authorizer
	// Tokens checks agent tokens. Nil refuses every agent token.
	Tokens   TokenAuthorizer
	TokenKey *TokenKey
	// TokenTTL overrides TokenTTL when not zero.
	TokenTTL time.Duration
	// Held, when set, says whether the server still holds the session a
	// valid resume token names, for the principal that proved itself. A
	// resume of a session it does not hold gets a new session, as with no
	// token. Nil takes every valid token.
	Held func(SessionID, Principal) bool
	Caps uint64
	// CapsFor, when set, gives the caps a principal gets from the caps its
	// client asked for and the server turned on. It may only take caps away.
	CapsFor func(p Principal, caps uint64) uint64
	// Known, when set, says whether the key or agent token that a valid
	// resume token names may still sign in. The client then waits among the
	// known clients of the listener until it proves its key. Nil lets no
	// resume token do that.
	Known func(Token) bool
	// EarlyVerbs names the verbs a client may send before it proves its key,
	// with a valid resume token. EarlyVerb answers them. Nil means
	// DefaultEarlyVerbs. A verb on this list is open to anyone who holds a
	// stolen resume token or replays a client's first flight. Never add a
	// verb that changes state or shows pane content, windows or mail, such
	// as capture-pane, list-windows or read-agent-messages.
	EarlyVerbs map[string]bool
	// AuthTimeout overrides AuthTimeout when not zero.
	AuthTimeout time.Duration
	// PreAuthTimeout overrides PreAuthTimeout when not zero.
	PreAuthTimeout time.Duration
	// Node is the server's node id, sent in Welcome. Set it to the node id
	// of the Identity the listener serves, or leave it zero to send none.
	Node transport.NodeID
	// Relays are the relay URLs the server homes on, at most 3. Welcome
	// carries them.
	Relays []string
	// RelayTicket, when set, signs a relay ticket for the relay key of a
	// client that sent one in Hello. Welcome carries it. The server calls it
	// only after the client proved its SSH key.
	RelayTicket func(client transport.NodeID) []byte
	EarlyVerb   EarlyFunc
	now         func() time.Time
}

func (c *ServerConfig) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

// ServerSession is a client that proved its key.
type ServerSession struct {
	Conn      transport.Conn
	Control   transport.Stream
	Reader    *frame.Reader
	Writer    *frame.Writer
	ID        SessionID
	Principal Principal
	// Resumed is true when the client brought a valid token for this key, so
	// ID is the session it had before.
	Resumed bool
	// Panes are the output offsets the client holds, from its Hello.
	Panes []PaneSeq
	// Caps are the optional features the client asked for in its Hello and
	// the server turned on. Welcome carries them.
	Caps uint64
	// EarlyVerbs counts the verbs answered before the key proof.
	EarlyVerbs int
}

func handshakeDone(c transport.Conn) bool {
	select {
	case <-c.HandshakeComplete():
		return true
	default:
		return false
	}
}

// Accept runs the server side of the handshake on a new connection. On
// failure it closes the connection. A refused key or a broken setup counts
// as a failure for the address of the peer (see transport.Fail).
func Accept(ctx context.Context, c transport.Conn, cfg *ServerConfig) (*ServerSession, error) {
	limit := cfg.AuthTimeout
	if limit == 0 {
		limit = AuthTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	refused := false
	s, code, err := accept(ctx, c, cfg, &refused)
	if err != nil {
		if code == CodeOK {
			code = CodeProtocol
		}
		if refused || errors.Is(err, ErrProtocol) || errors.Is(err, errTooManyEarlyVerbs) {
			transport.Fail(c)
		}
		_ = c.CloseWithError(uint64(code), err.Error())
		return nil, err
	}
	return s, nil
}

var errBackingOff = errors.New("trp: too many failures from this address, try again later")

var errPreAuthTimeout = errors.New("trp: no key proof came in time")

var errTooManyEarlyVerbs = errors.New("trp: too many verbs before authentication")

func accept(ctx context.Context, c transport.Conn, cfg *ServerConfig, refused *bool) (*ServerSession, int, error) {
	hctx, hcancel := context.WithTimeout(ctx, HandshakeTimeout)
	defer hcancel()
	st, err := c.AcceptStream(hctx)
	if err != nil {
		return nil, CodeTimeout, err
	}
	stop := context.AfterFunc(ctx, func() { _ = st.SetReadDeadline(time.Now()) })
	defer stop()
	_ = st.SetReadDeadline(time.Now().Add(HandshakeTimeout))
	r := frame.NewReader(st)
	w := frame.NewWriter(st)
	f, err := r.Next()
	if err != nil {
		return nil, CodeProtocol, err
	}
	var open StreamOpen
	if f.Type != frame.TypeStreamOpen || open.Decode(f.Body) != nil || frame.Family(open.Family) != frame.FamilyControl {
		return nil, CodeProtocol, ErrProtocol
	}
	if f, err = r.Next(); err != nil {
		return nil, CodeProtocol, err
	}
	var hello Hello
	if f.Type != frame.TypeHello || hello.Decode(f.Body) != nil || hello.Version != Version {
		return nil, CodeProtocol, ErrProtocol
	}
	pre := cfg.PreAuthTimeout
	if pre == 0 {
		pre = PreAuthTimeout
	}
	preDeadline := time.Now().Add(pre)
	_ = st.SetReadDeadline(preDeadline)
	early := cfg.EarlyVerbs
	if early == nil {
		early = DefaultEarlyVerbs
	}
	var tok Token
	tokOK := false
	if len(hello.ResumeToken) > 0 && cfg.TokenKey != nil {
		tok, err = cfg.TokenKey.Check(hello.ResumeToken, cfg.clock())
		tokOK = err == nil
	}
	if tokOK && cfg.Known != nil && cfg.Known(tok) {
		transport.Recognize(c, string(tok.Session[:]))
	}
	if transport.Restricted(c) {
		return nil, transport.CodeBusy, errBackingOff
	}
	sess := &ServerSession{Conn: c, Control: st, Reader: r, Writer: w, Panes: hello.Panes, Caps: hello.Caps & cfg.Caps}
	relayKey, _ := transport.NodeIDFromBytes(hello.RelayKey)
	tries, verbs := 0, 0
	for {
		f, err := r.Next()
		if err != nil {
			if tries == 0 && errors.Is(err, os.ErrDeadlineExceeded) && ctx.Err() == nil && !time.Now().Before(preDeadline) {
				return nil, CodeTimeout, errPreAuthTimeout
			}
			return nil, CodeProtocol, err
		}
		switch f.Type {
		case frame.TypeVerb:
			verbs++
			if verbs > MaxEarlyVerbs {
				return nil, CodeProtocol, errTooManyEarlyVerbs
			}
			var v Verb
			if v.Decode(f.Body) != nil {
				return nil, CodeProtocol, ErrProtocol
			}
			res := VerbResult{ID: v.ID}
			if tokOK && early[v.Name] && cfg.EarlyVerb != nil {
				out, err := cfg.EarlyVerb(ctx, tok, &v)
				if err != nil {
					res.Error = err.Error()
				} else {
					res.Result = out
					sess.EarlyVerbs++
				}
			} else {
				res.Error = errNotEarly
			}
			if err := w.WriteFrame(frame.TypeVerbResult, res.Append(nil)); err != nil {
				return nil, CodeProtocol, err
			}
		case frame.TypeAuth:
			if !handshakeDone(c) {
				return nil, CodeProtocol, ErrProtocol
			}
			if transport.Restricted(c) {
				return nil, transport.CodeBusy, errBackingOff
			}
			tries++
			if tries == 1 {
				if dl, ok := ctx.Deadline(); ok && ctx.Err() == nil {
					_ = st.SetReadDeadline(dl)
				}
			}
			if tries > maxAuthTries {
				return nil, CodeNotAuthorized, ErrRefused
			}
			var a Auth
			if a.Decode(f.Body) != nil || (len(a.Sig) > 0) == (len(a.Token) > 0) {
				return nil, CodeProtocol, ErrProtocol
			}
			p, err := checkAuth(c, cfg, &a)
			if err != nil {
				*refused = true
				res := AuthResult{Message: err.Error()}
				if err := w.WriteFrame(frame.TypeAuthResult, res.Append(nil)); err != nil {
					return nil, CodeProtocol, err
				}
				continue
			}
			transport.Admit(c)
			sess.Principal = p
			if cfg.CapsFor != nil {
				sess.Caps &= cfg.CapsFor(p, sess.Caps)
			}
			if tokOK && tok.BoundToPrincipal(p) && (cfg.Held == nil || cfg.Held(tok.Session, p)) {
				sess.ID, sess.Resumed = tok.Session, true
			} else {
				sess.ID = NewSessionID()
			}
			ttl := cfg.TokenTTL
			if ttl == 0 {
				ttl = TokenTTL
			}
			wel := Welcome{SessionID: sess.ID[:], Caps: sess.Caps, Resumed: sess.Resumed, Principal: p.Fingerprint, Scopes: p.Scopes}
			if !cfg.Node.IsZero() {
				wel.Node = cfg.Node[:]
			}
			wel.Relays = cfg.Relays
			if !relayKey.IsZero() && cfg.RelayTicket != nil && len(cfg.Relays) > 0 {
				wel.RelayTicket = cfg.RelayTicket(relayKey)
			}
			if cfg.TokenKey != nil {
				wel.ResumeToken = cfg.TokenKey.MintFor(sess.ID, p, cfg.clock().Add(ttl))
			}
			if err := w.WriteFrame(frame.TypeWelcome, wel.Append(nil)); err != nil {
				return nil, CodeProtocol, err
			}
			if !stop() {
				return nil, CodeTimeout, context.DeadlineExceeded
			}
			_ = st.SetReadDeadline(time.Time{})
			return sess, CodeOK, nil
		default:
			return nil, CodeProtocol, ErrProtocol
		}
	}
}

func checkAuth(c transport.Conn, cfg *ServerConfig, a *Auth) (Principal, error) {
	if len(a.Token) > 0 {
		return checkToken(c, cfg, a.Token)
	}
	claimed, err := proofKey(a.Sig)
	if err != nil {
		return Principal{}, err
	}
	p, authErr := Principal{}, ErrNotAuthorized
	if cfg.Authorizer != nil {
		p, authErr = cfg.Authorizer.Authorize(claimed, c.RemoteAddr())
	}
	msg, err := c.ExportKeyingMaterial(ExporterLabel, nil, ExporterLen)
	if err != nil {
		return Principal{}, err
	}
	if _, err := VerifyProof(a.Sig, msg); err != nil {
		return Principal{}, ErrBadSignature
	}
	if authErr != nil {
		return Principal{}, authErr
	}
	p.Token, p.Scopes = "", nil
	return p, nil
}

func checkToken(c transport.Conn, cfg *ServerConfig, tok []byte) (Principal, error) {
	if cfg.Tokens == nil {
		return Principal{}, errNoTokens
	}
	p, err := cfg.Tokens.AuthorizeToken(tok, c.RemoteAddr())
	if err != nil {
		return Principal{}, err
	}
	if p.Token == "" || p.Key != nil {
		return Principal{}, ErrTokenRefused
	}
	if len(p.Scopes) == 0 {
		return Principal{}, errNoScope
	}
	if len(p.Token) > maxTokenID || len(p.Scopes) > maxScopes || slices.ContainsFunc(p.Scopes, func(s string) bool { return s == "" || len(s) > maxScope }) {
		return Principal{}, errBadScopes
	}
	p.Fingerprint = "token:" + p.Token
	return p, nil
}

const maxTokenID = 128

var (
	errNoTokens  = errors.New("trp: this server does not accept agent tokens")
	errNoScope   = errors.New("trp: the agent token has no scope, so it grants nothing")
	errBadScopes = errors.New("trp: the agent token has an id or scopes a client cannot read")
)

// ClientConfig sets how a client opens a session.
type ClientConfig struct {
	// Signers are the keys to try, in order.
	Signers []ssh.Signer
	// Token is an agent token. When it is set, the client gives it in
	// place of a key proof, and does not use Signers.
	Token       []byte
	ResumeToken []byte
	Panes       []PaneSeq
	Caps        uint64
	Build       string
	// EarlyVerbs go right after the Hello, in 0-RTT data when the connection
	// has a ticket. Send only read-only verbs here.
	EarlyVerbs []Verb
	// Pin is the pin the transport checked. A Welcome whose node id gives
	// another pin closes the connection. Zero means the client takes no
	// node id from Welcome.
	Pin transport.Pin
	// RelayKey is the node id of the client on a relay. The server gives a
	// relay ticket for it in Welcome. Zero sends none.
	RelayKey transport.NodeID
}

// ClientSession is an open session on the client side.
type ClientSession struct {
	Conn        transport.Conn
	Control     transport.Stream
	Reader      *frame.Reader
	Writer      *frame.Writer
	ID          SessionID
	ResumeToken []byte
	Resumed     bool
	Caps        uint64
	// Key is the key the server accepted. Nil for an agent token.
	Key ssh.PublicKey
	// Scopes are the scopes of the accepted agent token, from Welcome.
	Scopes []string
	// EarlyResults answer EarlyVerbs, in order.
	EarlyResults []VerbResult
	// Node is the server's node id from Welcome, once checked against
	// ClientConfig.Pin. Zero when the server sent none or the client has no
	// pin.
	Node transport.NodeID
	// Relays and RelayTicket are the relays of the server and a ticket for
	// ClientConfig.RelayKey, from Welcome. They are set only with Node.
	Relays      []string
	RelayTicket []byte
}

// ErrNodeMismatch reports a Welcome whose node id does not give the pin the
// transport checked.
var ErrNodeMismatch = errors.New("trp: the node id in Welcome does not match the server key")

// Handshake runs the client side of the handshake. It sends the Hello and the
// early verbs at once, waits for the TLS handshake, then proves each key in
// turn until the server accepts one.
//
// A server that cannot read the session ticket of the client refuses the 0-RTT
// data. Handshake then sends the Hello again on the same connection.
func Handshake(ctx context.Context, c transport.Conn, cfg *ClientConfig) (*ClientSession, error) {
	if len(cfg.Signers) == 0 && len(cfg.Token) == 0 {
		return nil, errors.New("trp: no key to prove")
	}
	sess, err := handshake(ctx, c, cfg)
	if !errors.Is(err, transport.ErrEarlyRejected) {
		return sess, err
	}
	again, ok := c.(transport.EarlyRetrier)
	if !ok {
		return nil, err
	}
	if err := again.RetryAfterEarlyReject(ctx); err != nil {
		return nil, closeCause(c, err)
	}
	return handshake(ctx, c, cfg)
}

func handshake(ctx context.Context, c transport.Conn, cfg *ClientConfig) (*ClientSession, error) {
	st, err := c.OpenStream(ctx)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = st.SetReadDeadline(time.Now()) })
	defer stop()
	r := frame.NewReader(st)
	w := frame.NewWriter(st)
	open := StreamOpen{Family: uint32(frame.FamilyControl)}
	hello := Hello{Version: Version, Caps: cfg.Caps, ResumeToken: cfg.ResumeToken, Panes: cfg.Panes, Build: cfg.Build}
	if !cfg.RelayKey.IsZero() {
		hello.RelayKey = cfg.RelayKey[:]
	}
	buf, _ := frame.Append(nil, frame.TypeStreamOpen, open.Append(nil))
	buf, _ = frame.Append(buf, frame.TypeHello, hello.Append(nil))
	for i := range cfg.EarlyVerbs {
		var err error
		if buf, err = frame.Append(buf, frame.TypeVerb, cfg.EarlyVerbs[i].Append(nil)); err != nil {
			return nil, err
		}
	}
	if _, err := st.Write(buf); err != nil {
		return nil, err
	}
	select {
	case <-c.HandshakeComplete():
	case <-c.Context().Done():
		return nil, closeCause(c, transport.ErrClosed)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	msg, err := c.ExportKeyingMaterial(ExporterLabel, nil, ExporterLen)
	if err != nil {
		return nil, err
	}
	sess := &ClientSession{Conn: c, Control: st, Reader: r, Writer: w}
	next := 0
	sendNext := func() error {
		if len(cfg.Token) > 0 {
			if next > 0 {
				return ErrRefused
			}
			next++
			a := Auth{Token: cfg.Token}
			return w.WriteFrame(frame.TypeAuth, a.Append(nil))
		}
		if next >= len(cfg.Signers) || next >= maxAuthTries {
			return ErrRefused
		}
		sig, err := signWatched(ctx, c, cfg.Signers[next], msg)
		if err != nil {
			return err
		}
		next++
		a := Auth{Sig: sig}
		return w.WriteFrame(frame.TypeAuth, a.Append(nil))
	}
	if err := sendNext(); err != nil {
		return nil, err
	}
	for {
		f, err := r.Next()
		if err != nil {
			return nil, closeCause(c, err)
		}
		switch f.Type {
		case frame.TypeVerbResult:
			var v VerbResult
			if v.Decode(f.Body) != nil {
				return nil, ErrProtocol
			}
			sess.EarlyResults = append(sess.EarlyResults, v)
		case frame.TypeAuthResult:
			if len(cfg.Token) > 0 {
				var res AuthResult
				if res.Decode(f.Body) != nil {
					return nil, ErrProtocol
				}
				return nil, &TokenRefusedError{Reason: res.Message}
			}
			if err := sendNext(); err != nil {
				return nil, err
			}
		case frame.TypeWelcome:
			var wel Welcome
			if wel.Decode(f.Body) != nil || len(wel.SessionID) != len(sess.ID) {
				return nil, ErrProtocol
			}
			copy(sess.ID[:], wel.SessionID)
			sess.ResumeToken = wel.ResumeToken
			sess.Resumed = wel.Resumed
			sess.Caps = wel.Caps
			sess.Scopes = wel.Scopes
			if len(cfg.Token) == 0 {
				sess.Key = cfg.Signers[next-1].PublicKey()
			}
			if len(wel.Node) != 0 && !cfg.Pin.IsZero() {
				node, _ := transport.NodeIDFromBytes(wel.Node)
				if node.Pin() != cfg.Pin {
					_ = c.CloseWithError(CodeProtocol, ErrNodeMismatch.Error())
					return nil, ErrNodeMismatch
				}
				sess.Node = node
				sess.Relays, sess.RelayTicket = wel.Relays, wel.RelayTicket
			}
			return sess, nil
		default:
			return nil, ErrProtocol
		}
	}
}

// TokenRefusedError reports an agent token that the server refused, with
// the reason the server gave. It matches ErrRefused with errors.Is.
type TokenRefusedError struct {
	Reason string
}

func (e *TokenRefusedError) Error() string {
	if e.Reason == "" {
		return "trp: the server refused the agent token"
	}
	return "trp: the server refused the agent token: " + e.Reason
}

// Is makes errors.Is(err, ErrRefused) true.
func (e *TokenRefusedError) Is(target error) bool { return target == ErrRefused }

func closeCause(c transport.Conn, err error) error {
	select {
	case <-c.Context().Done():
		if cause := transport.Cause(c); cause != nil {
			return cause
		}
	case <-time.After(100 * time.Millisecond):
	}
	return err
}

type signed struct {
	sig []byte
	err error
}

func signWatched(ctx context.Context, c transport.Conn, s ssh.Signer, msg []byte) ([]byte, error) {
	done := make(chan signed, 1)
	go func() {
		sig, err := SignProof(s, msg)
		done <- signed{sig, err}
	}()
	select {
	case r := <-done:
		return r.sig, r.err
	case <-ctx.Done():
		return nil, ErrSignTimeout
	case <-c.Context().Done():
		return nil, closeCause(c, ErrSignTimeout)
	}
}

// ErrSignTimeout reports a key that did not sign in time, such as an
// ssh-agent confirm prompt or a hardware key that nobody touched.
var ErrSignTimeout = errors.New("trp: the SSH key did not sign in time; answer the ssh-agent prompt or touch the key")
