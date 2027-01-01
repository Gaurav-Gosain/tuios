package daemonclient

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

// VerbClient is a minimal client for the line-delimited JSON verb protocol. It
// is the counterpart the tuios CLI uses to drive the daemon's control surface.
// One call is in flight at a time; it is safe for sequential use from a single
// goroutine (the callMu guards against accidental concurrent Call).
type VerbClient struct {
	conn   net.Conn
	r      *bufio.Reader
	nextID int
	callMu sync.Mutex

	daemon *DaemonHandshake
	host   string
	broken error
	redial func() (*VerbClient, error)

	connMu sync.Mutex
	closed bool
}

// SetRedial gives the client a way to open a new connection to the same
// daemon. A call the daemon did not run (VerbNotSent), such as one a live
// upgrade refused, then goes again on a new connection, and the caller does
// not see the failure.
func (c *VerbClient) SetRedial(dial func() (*VerbClient, error)) { c.redial = dial }

// OpenPeer opens an independent connection to the same daemon.
func (c *VerbClient) OpenPeer() (*VerbClient, error) {
	if c.redial == nil {
		return nil, errors.New("no dialer for this connection")
	}
	return c.redial()
}

func (c *VerbClient) moveToNewConnection() bool {
	if c.redial == nil {
		return false
	}
	next, err := c.redial()
	if err != nil {
		return false
	}
	c.connMu.Lock()
	defer c.connMu.Unlock()
	if c.closed {
		_ = next.conn.Close()
		return false
	}
	_ = c.conn.Close()
	c.conn, c.r, c.nextID, c.daemon, c.broken = next.conn, next.r, next.nextID, next.daemon, next.broken
	return true
}

// ErrVerbClientBroken is wrapped by every call on a connection an earlier
// call left out of step. Dial again.
var ErrVerbClientBroken = errfmt.Errorf("the verb connection is out of step after an earlier failed call. Dial again")

// HostCallGuard, when set, is asked about every call a client makes to
// another machine's daemon (a client that SetHost named). An error refuses
// the call before it is sent.
var HostCallGuard func(verb string, params any) error

type verbNotSentError struct{ err error }

func (e *verbNotSentError) Error() string { return e.err.Error() }
func (e *verbNotSentError) Unwrap() error { return e.err }

func BeforeRequest(err error) error {
	if err == nil {
		return nil
	}
	return &verbNotSentError{err}
}

// VerbNotSent reports whether the daemon did not run a call: its request did
// not reach the daemon, or a live upgrade refused it first. Such a call may go
// again on a new connection. A call that failed later may have run.
func VerbNotSent(err error) bool {
	_, ok := errors.AsType[*verbNotSentError](err)
	return ok || VerbErrCode(err) == ErrVerbUpgradeTryAgain
}

type verbReplyLostError struct{ err error }

func (e *verbReplyLostError) Error() string { return e.err.Error() }
func (e *verbReplyLostError) Unwrap() error { return e.err }

// VerbReplyLost reports whether a call went to the daemon and no answer came
// back. The daemon may have run it. Only a call that is safe to run twice may
// go again.
func VerbReplyLost(err error) bool {
	_, ok := errors.AsType[*verbReplyLostError](err)
	return ok && !VerbNotSent(err)
}

// VerbCallError is returned by VerbClient.Call when the daemon answers with an
// error envelope. It exposes the stable string code and the structured hint
// alongside the message, so a caller can render the remedy the daemon named.
type VerbCallError struct {
	Code    string
	Message string
	Hint    *VerbHint
}

// ErrorCode returns the daemon's stable error code, such as unknown_verb, for
// a caller that tests it through an interface rather than this type.
func (e *VerbCallError) ErrorCode() string { return e.Code }

// Is matches ErrTooManyConnections for the refusal of a daemon whose
// socket is full.
func (e *VerbCallError) Is(target error) bool {
	return target == ErrTooManyConnections && e.Code == ErrVerbTooManyConnections
}

func (e *VerbCallError) Error() string {
	if e.Code == "" {
		return e.Message
	}
	return fmt.Sprintf("%s (%s)", e.Message, e.Code)
}

// VerbErrCode is the code of err when it is, or wraps, a VerbCallError, and
// "" otherwise.
func VerbErrCode(err error) string {
	if ce, ok := errors.AsType[*VerbCallError](err); ok {
		return ce.Code
	}
	return ""
}

// New wraps conn as a verb client without the hello exchange. br, when not
// nil, is a reader on conn that already holds bytes the caller read ahead.
// Call Hello before any other verb.
func New(conn net.Conn, br *bufio.Reader) *VerbClient {
	if br == nil {
		br = bufio.NewReader(conn)
	}
	return &VerbClient{conn: conn, r: br}
}

// NewConn speaks the verb protocol on conn, a connection to a daemon that
// the caller opened, such as a link stream a phone opened to a computer. It
// says hello and returns the client. It presents no pane token: the caller
// is not in a pane of that daemon.
func NewConn(conn net.Conn, clientVersion string) (*VerbClient, error) {
	c := New(conn, nil)
	if err := c.Hello(clientVersion); err != nil {
		_ = c.Close()
		return nil, BeforeRequest(err)
	}
	return c, nil
}

// Hello performs the hello exchange, announcing clientVersion, and keeps
// what the daemon reported (Daemon).
func (c *VerbClient) Hello(clientVersion string) error {
	hs, err := c.handshake(clientVersion)
	if err != nil {
		return err
	}
	c.connMu.Lock()
	c.daemon = hs
	c.connMu.Unlock()
	return nil
}

// SetHost marks the client as connected to the daemon on host, through this
// machine's daemon. HostCallGuard then sees every call.
func (c *VerbClient) SetHost(host string) { c.host = host }

// Detach hands over the connection and the reader that holds any bytes
// read ahead, for a caller that turns the connection into a raw byte
// stream after a verb (port-connect). The client takes no more calls.
func (c *VerbClient) Detach() (net.Conn, *bufio.Reader) {
	c.callMu.Lock()
	c.broken = errfmt.Errorf("the connection carries a raw stream")
	c.callMu.Unlock()
	return c.conn, c.r
}

// Daemon returns what the daemon reported during the handshake. Its Protocol is
// zero when the daemon predates the handshake verb. It is nil only for a client
// built without dialing.
func (c *VerbClient) Daemon() *DaemonHandshake {
	c.connMu.Lock()
	defer c.connMu.Unlock()
	return c.daemon
}

// Close closes the underlying connection. It is safe on a nil client.
//
//go:noinline
func (c *VerbClient) Close() error {
	if c == nil {
		return nil
	}
	c.connMu.Lock()
	defer c.connMu.Unlock()
	c.closed = true
	if c.conn == nil {
		return nil
	}
	return c.conn.Close()
}

// ReadEventLine reads the next line the daemon pushes on a connection that
// has subscribed, without the trailing newline. A timeout of zero or less
// waits for as long as it takes, which is what a stream reader wants: an
// event stream can sit silent for hours and still be healthy.
func (c *VerbClient) ReadEventLine(timeout time.Duration) ([]byte, error) {
	c.callMu.Lock()
	defer c.callMu.Unlock()
	deadline := time.Time{}
	if timeout > 0 {
		deadline = time.Now().Add(timeout)
	}
	_ = c.conn.SetReadDeadline(deadline)
	line, err := c.r.ReadBytes('\n')
	if err != nil {
		return nil, err
	}
	return bytes.TrimRight(line, "\r\n"), nil
}

const defaultCallTimeout = 30 * time.Second

const notRunResends = 3

// Call sends a verb request with the given params (may be nil) and returns the
// raw result object. A daemon error envelope is returned as a *VerbCallError.
//
//go:noinline
func (c *VerbClient) Call(verb string, params any) (json.RawMessage, error) {
	return c.CallWithTimeout(verb, params, defaultCallTimeout)
}

type request struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Verb   string          `json:"verb"`
	Params json.RawMessage `json:"params,omitempty"`
}

type responseError struct {
	Code    string    `json:"code"`
	Message string    `json:"message"`
	Hint    *VerbHint `json:"hint,omitempty"`
}

type response struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *responseError  `json:"error,omitempty"`
}

// CallWithTimeout is Call with an explicit read deadline. wait-for blocks for as
// long as its own timeout, so a caller that passes one larger than the default
// must widen this deadline too or the connection gives up before the daemon
// answers, turning a satisfied wait into a read failure.
func (c *VerbClient) CallWithTimeout(verb string, params any, timeout time.Duration) (json.RawMessage, error) {
	if c.host != "" && HostCallGuard != nil {
		if err := HostCallGuard(verb, params); err != nil {
			return nil, err
		}
	}
	c.callMu.Lock()
	defer c.callMu.Unlock()
	if c.broken != nil {
		return nil, &verbNotSentError{errfmt.Errorf("%w (%v)", ErrVerbClientBroken, c.broken)}
	}
	if fields, ok := params.(map[string]any); c.host != "" && ok && fields != nil && (verb == "queue-prompt" || verb == "send-agent-message") {
		return LinkedSend(verb, fields, func(p map[string]any) (json.RawMessage, error) {
			return c.sendRequest(verb, p, timeout)
		}, func(err error) bool { return VerbReplyLost(err) && c.moveToNewConnection() })
	}
	return c.sendRequest(verb, params, timeout)
}

func (c *VerbClient) sendRequest(verb string, params any, timeout time.Duration) (json.RawMessage, error) {
	raw, err := c.exchange(verb, params, timeout)
	for range notRunResends {
		if !VerbNotSent(err) || !c.moveToNewConnection() {
			break
		}
		raw, err = c.exchange(verb, params, timeout)
	}
	return raw, err
}

// Answer is the answer to one call of CallTogether.
type Answer struct {
	Result json.RawMessage
	Err    error
}

const togetherMax = 64

// CallTogether calls verb once with each of params and sends the calls before
// it reads the first answer, so they share a round trip. The daemon runs them
// in order. It returns at least one answer, in the order of params, and can
// return fewer than it got: the caller calls again with the rest. The timeout
// is for each answer. Use it only for a call that is safe to run twice.
func (c *VerbClient) CallTogether(verb string, params []map[string]any, timeout time.Duration) []Answer {
	params = params[:min(len(params), togetherMax)]
	if c.host != "" && HostCallGuard != nil {
		for i, p := range params {
			if err := HostCallGuard(verb, p); err != nil {
				if i == 0 {
					return []Answer{{Err: err}}
				}
				params = params[:i]
				break
			}
		}
	}
	c.callMu.Lock()
	defer c.callMu.Unlock()
	if c.broken != nil {
		return []Answer{{Err: &verbNotSentError{errfmt.Errorf("%w (%v)", ErrVerbClientBroken, c.broken)}}}
	}
	first := c.nextID + 1
	var lines []byte
	for _, p := range params {
		line, err := c.encode(verb, p)
		if err != nil {
			return []Answer{{Err: err}}
		}
		lines = append(lines, line...)
	}
	conn, wrote := c.conn, make(chan struct{})
	_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	go func() {
		defer close(wrote)
		_, _ = conn.Write(lines)
	}()
	out := make([]Answer, 0, len(params))
	for i := range params {
		raw, err := c.receive(first+i, timeout)
		out = append(out, Answer{raw, err})
		if c.broken != nil {
			_ = conn.SetWriteDeadline(time.Now())
			break
		}
	}
	<-wrote
	return out
}

// StateRead describes a read in a session snapshot.
type StateRead struct {
	Verb   string
	Params any
	Result json.RawMessage
	Err    error
}

// ReadState sends independent reads together. The daemon answers each line in
// order. A verb error still leaves the remaining replies to be consumed.
func (c *VerbClient) ReadState(reads []*StateRead) error {
	for _, r := range reads {
		switch r.Verb {
		case "list-sessions", "list-windows", "session-info", "layout-tree":
		default:
			return errfmt.Errorf("cannot read state with %q", r.Verb)
		}
		if c.host != "" && HostCallGuard != nil {
			if err := HostCallGuard(r.Verb, r.Params); err != nil {
				return err
			}
		}
	}
	return c.readTogether(reads)
}

func (c *VerbClient) readTogether(reads []*StateRead) error {
	c.callMu.Lock()
	defer c.callMu.Unlock()
	if c.broken != nil {
		return &verbNotSentError{errfmt.Errorf("%w (%v)", ErrVerbClientBroken, c.broken)}
	}
	for len(reads) > 0 {
		n := min(len(reads), 16)
		first := c.nextID + 1
		var lines []byte
		for _, r := range reads[:n] {
			line, err := c.encode(r.Verb, r.Params)
			if err != nil {
				return err
			}
			lines = append(lines, line...)
		}
		_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if _, err := c.conn.Write(lines); err != nil {
			c.broken = err
			return &verbNotSentError{errfmt.Errorf("failed to send request: %w", err)}
		}
		for i := range n {
			reads[i].Result, reads[i].Err = c.receive(first+i, defaultCallTimeout)
			if c.broken != nil {
				return reads[i].Err
			}
		}
		reads = reads[n:]
	}
	return nil
}

func (c *VerbClient) encode(verb string, params any) ([]byte, error) {
	c.nextID++
	var rawParams json.RawMessage
	if params != nil {
		p, err := jsonx.Marshal(params)
		if err != nil {
			return nil, errfmt.Errorf("failed to encode params: %w", err)
		}
		rawParams = p
	}

	line, err := jsonx.Marshal(request{
		ID:     json.RawMessage(fmt.Sprintf("%d", c.nextID)),
		Verb:   verb,
		Params: rawParams,
	})
	if err != nil {
		return nil, errfmt.Errorf("failed to encode request: %w", err)
	}
	return append(line, '\n'), nil
}

func (c *VerbClient) exchange(verb string, params any, timeout time.Duration) (json.RawMessage, error) {
	line, err := c.encode(verb, params)
	if err != nil {
		return nil, err
	}

	_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if n, err := c.conn.Write(line); err != nil {
		c.broken = err
		if n == len(line) {
			return nil, &verbReplyLostError{err}
		}
		return nil, &verbNotSentError{errfmt.Errorf("failed to send request: %w", err)}
	}
	return c.receive(c.nextID, timeout)
}

func (c *VerbClient) receive(id int, timeout time.Duration) (json.RawMessage, error) {
	_ = c.conn.SetReadDeadline(time.Now().Add(timeout))
	respLine, err := c.r.ReadBytes('\n')
	if err != nil {
		c.broken = err
		return nil, &verbReplyLostError{errfmt.Errorf("failed to read response: %w", err)}
	}

	var resp response
	if err := jsonx.Unmarshal(respLine, &resp); err != nil {
		c.broken = err
		return nil, &verbReplyLostError{errfmt.Errorf("failed to decode response: %w", err)}
	}
	if len(resp.ID) > 0 && string(bytes.TrimSpace(resp.ID)) != fmt.Sprintf("%d", id) {
		c.broken = errfmt.Errorf("reply %s to request %d", resp.ID, id)
		return nil, &verbReplyLostError{errfmt.Errorf("%w (%v)", ErrVerbClientBroken, c.broken)}
	}
	if resp.Error != nil {
		return nil, &VerbCallError{
			Code:    resp.Error.Code,
			Message: resp.Error.Message,
			Hint:    resp.Error.Hint,
		}
	}
	if len(resp.Result) == 0 {
		return json.RawMessage("null"), nil
	}
	return resp.Result, nil
}
