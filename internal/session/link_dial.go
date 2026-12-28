package session

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"net"
	"os"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/daemonsock"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

const linkDialTimeout = 5 * time.Second

const maxLinkHandshakeReply = 64 * 1024

// ErrLinkSocketMissing reports a daemon that holds links to a policy and whose
// link sockets cannot be reached. The proxy refuses the stream rather than
// dialling the daemon's own socket, which has no policy.
var ErrLinkSocketMissing = errors.New("the daemon here holds links to a policy and its link socket cannot be reached")

// DialForLink connects one link stream to this machine's daemon.
//
// It dials the link-human socket for a stream the hub vouched for, else the
// link socket, so the daemon marks the connection as from another machine. It
// then names the machine with the link-peer handshake: pinned when the proxy
// was started with --as, which wins over anything the hub said, else the name
// the hub gave for itself in the stream's open frame. The handshake goes first
// and is answered before a byte of the hub's is relayed, so nothing the hub
// sends can name the peer.
//
// A daemon from before the handshake answers it with unknown_verb. The proxy
// then dials again and relays without it, which is how that daemon always
// linked.
//
// A daemon with no link socket at all is either from before link sockets, and
// then the proxy uses its main socket as it always did, or it is a daemon that
// failed to open one or does not accept yet. hello tells them apart: only a
// daemon whose hello answer lacks link_policy is reached on its main socket,
// which would give the hub everything. A proxy pinned with --as never falls
// back.
func DialForLink(socketPath string, open federation.StreamOpen, pinnedPeer, pairID string) (net.Conn, error) {
	return DialForLinkX11(socketPath, open, pinnedPeer, pairID, "", "")
}

// DialForLinkX11 is DialForLink for a link that forwards X11: it tells the
// daemon the display and Xauthority file that panes opened over this
// connection get. Empty values give none.
func DialForLinkX11(socketPath string, open federation.StreamOpen, pinnedPeer, pairID, display, xauthority string) (net.Conn, error) {
	return dialForLink(socketPath, open, linkIdentityOf(open, pinnedPeer, pairID), display, xauthority)
}

// DialForSharedLink is DialForLink for a process that carries the links of
// several machines, as the TRP server does. linkID names the link. The kernel
// gives every such link the same process id, so the daemon needs linkID to
// refuse a human_nonce that was made on another link.
func DialForSharedLink(socketPath string, open federation.StreamOpen, pinnedPeer, pairID, linkID string) (net.Conn, error) {
	id := linkIdentityOf(open, pinnedPeer, pairID)
	id.link = linkID
	return dialForLink(socketPath, open, id, "", "")
}

func linkIdentityOf(open federation.StreamOpen, pinnedPeer, pairID string) linkIdentity {
	id := linkIdentity{peer: open.From, pane: open.Pane, paneAgent: open.PaneAgent, key: open.Key}
	if pinnedPeer != "" {
		id.peer, id.pinned, id.pair = pinnedPeer, true, pairID
	}
	return id
}

func dialForLink(socketPath string, open federation.StreamOpen, id linkIdentity, display, xauthority string) (net.Conn, error) {
	agent := os.Getenv("SSH_AUTH_SOCK")
	if open.Human {
		if conn, err := dialLinkSocket(LinkHumanSocketPath(socketPath), id, agent, display, xauthority); !daemonsock.Absent(err) {
			return conn, err
		}
	}
	conn, err := dialLinkSocket(LinkSocketPath(socketPath), id, agent, display, xauthority)
	if err == nil {
		return conn, nil
	}
	if !daemonsock.Absent(err) {
		return nil, err
	}
	old, err := daemonPredatesLinkSockets(socketPath)
	if err != nil {
		return nil, err
	}
	if !old || id.pinned {
		return nil, ErrLinkSocketMissing
	}
	return daemonsock.Dial(socketPath)
}

type linkHandshakeError struct{ verr *verbError }

func (e *linkHandshakeError) Error() string { return "link-peer refused: " + e.verr.Error() }

type linkIdentity struct {
	peer   string
	pinned bool
	pair   string
	link   string

	pane      string
	paneAgent bool
	key       string
}

func dialLinkSocket(path string, id linkIdentity, agent, display, xauthority string) (net.Conn, error) {
	conn, err := daemonsock.Dial(path)
	if err != nil {
		return nil, err
	}
	params := linkPeerParams(id, agent)
	if display != "" {
		params["x11_display"] = display
		params["x11_authority"] = xauthority
	}
	reply, verr, err := linkHandshake(conn, params)
	token := reply.CloseToken
	switch {
	case err != nil:
		_ = conn.Close()
		return nil, err
	case verr == nil:
		if token == "" {
			return conn, nil
		}
		return &linkConn{Conn: conn, path: path, id: id, token: token}, nil
	case verr.Code == ErrVerbUnknownVerb:
		_ = conn.Close()
		return daemonsock.Dial(path)
	case verr.Code == ErrVerbInvalidParams && id.pane != "":
		_ = conn.Close()
		id.pane, id.paneAgent, id.key = "", false, ""
		return dialLinkSocket(path, id, agent, display, xauthority)
	case verr.Code == ErrVerbInvalidParams && id.link != "":
		_ = conn.Close()
		id.link = ""
		return dialLinkSocket(path, id, agent, display, xauthority)
	default:
		_ = conn.Close()
		return nil, &linkHandshakeError{verr: verr}
	}
}

type linkPeerReply struct {
	CloseToken string `json:"close_token"`
	X11        *bool  `json:"x11"`
	X11Number  int    `json:"x11_number"`
}

func linkHandshake(conn net.Conn, params map[string]any) (linkPeerReply, *verbError, error) {
	req, err := jsonx.Marshal(verbRequest{
		ID:     json.RawMessage(`0`),
		Verb:   linkPolicyVerb,
		Params: mustJSON(params),
	})
	if err != nil {
		return linkPeerReply{}, nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(linkDialTimeout))
	defer func() { _ = conn.SetDeadline(time.Time{}) }()
	if _, err := conn.Write(append(req, '\n')); err != nil {
		return linkPeerReply{}, nil, err
	}
	line, err := readLineUnbuffered(conn, maxLinkHandshakeReply)
	if err != nil {
		return linkPeerReply{}, nil, err
	}
	var resp struct {
		Error  *verbError    `json:"error"`
		Result linkPeerReply `json:"result"`
	}
	if err := jsonx.Unmarshal(line, &resp); err != nil {
		return linkPeerReply{}, nil, errfmt.Errorf("the daemon's answer to link-peer cannot be read: %w", err)
	}
	return resp.Result, resp.Error, nil
}

type linkConn struct {
	net.Conn
	path  string
	id    linkIdentity
	token string
}

func (c *linkConn) NoteClosedOnPurpose() {
	conn, err := daemonsock.Dial(c.path)
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	params := linkPeerParams(c.id, "")
	params["closes"] = c.token
	_, _, _ = linkHandshake(conn, params)
}

func (c *linkConn) CloseWrite() error {
	if cw, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return nil
}

func linkPeerParams(id linkIdentity, agent string) map[string]any {
	p := map[string]any{"peer": id.peer, "pinned": id.pinned}
	if id.pair != "" {
		p["pair"] = id.pair
	}
	if id.link != "" {
		p["link"] = id.link
	}
	if id.pane != "" {
		p["pane"], p["pane_agent"] = id.pane, id.paneAgent
		if id.key != "" && !id.pinned {
			p["key"] = id.key
		}
	}
	if agent != "" {
		p["ssh_auth_sock"] = agent
	}
	return p
}

func readLineUnbuffered(conn net.Conn, limit int) ([]byte, error) {
	var buf bytes.Buffer
	one := make([]byte, 1)
	for buf.Len() < limit {
		if _, err := conn.Read(one); err != nil {
			return nil, err
		}
		if one[0] == '\n' {
			return buf.Bytes(), nil
		}
		buf.WriteByte(one[0])
	}
	return nil, errors.New("the daemon's reply line is too long")
}

func daemonPredatesLinkSockets(socketPath string) (bool, error) {
	conn, err := daemonsock.Dial(socketPath)
	if err != nil {
		return false, err
	}
	defer func() { _ = conn.Close() }()
	req, _ := jsonx.Marshal(verbRequest{ID: json.RawMessage(`0`), Verb: "hello"})
	_ = conn.SetDeadline(time.Now().Add(linkDialTimeout))
	if _, err := conn.Write(append(req, '\n')); err != nil {
		return false, nil
	}
	line, err := readLineUnbuffered(conn, maxLinkHandshakeReply)
	if err != nil {
		return false, nil
	}
	var resp struct {
		Result *struct {
			LinkPolicy bool `json:"link_policy"`
		} `json:"result"`
	}
	if jsonx.Unmarshal(line, &resp) != nil || resp.Result == nil {
		return false, nil
	}
	return !resp.Result.LinkPolicy, nil
}

// ValidLinkPeerName reports whether name can be a peer name, for stdio-proxy's
// --as flag.
func ValidLinkPeerName(name string) error {
	if name == "" || len(name) > 64 || !linkPeerPattern().MatchString(name) {
		return errfmt.Errorf("%q is not a machine name: use letters, digits, dot, dash and underscore", name)
	}
	return nil
}

// LinkX11Allowed asks the daemon whether the peer that opened offer may
// forward X11 here: the x11 capability of its link policy. It returns nil
// when it may, or an error the person on the other machine reads.
func LinkX11Allowed(socketPath string, offer federation.StreamOpen, pinnedPeer, pairID string) error {
	id := linkIdentity{peer: offer.From}
	if pinnedPeer != "" {
		id = linkIdentity{peer: pinnedPeer, pinned: true, pair: pairID}
	}
	peer := id.peer
	conn, err := daemonsock.Dial(LinkSocketPath(socketPath))
	if err != nil {
		if !daemonsock.Absent(err) {
			return err
		}
		return errors.New("the tuios daemon on this machine is not running")
	}
	defer func() { _ = conn.Close() }()
	reply, verr, err := linkHandshake(conn, linkPeerParams(id, ""))
	switch {
	case err != nil:
		return errors.New("the tuios daemon on this machine did not answer")
	case verr != nil:
		return errors.New(verr.Message)
	case reply.X11 == nil:
		return errors.New("the tuios daemon on this machine is too old to forward X11. Restart it with 'tuios kill-server'")
	case !*reply.X11:
		return errfmt.Errorf("this machine does not allow x11 for %s. Add x11 to allow in [hosts.%s] on this machine", cmp.Or(peer, "the other machine"), cmp.Or(peer, "NAME"))
	}
	return nil
}
