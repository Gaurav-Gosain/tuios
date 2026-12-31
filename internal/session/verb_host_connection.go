package session

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
)

// ErrVerbHostRefused reports a host whose link is up and cannot take another
// connection. Its remedy is to close one, which is why it does not share a
// code with host_unreachable, whose remedy is to fix the link.
const ErrVerbHostRefused = "host_refused"

func (d *Daemon) verbOpenHostConnection(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Host        string `json:"host"`
		SSHAuthSock string `json:"ssh_auth_sock"`
		HalfClose   bool   `json:"half_close"`
		Attach      bool   `json:"attach"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if p.Host == "" {
		return nil, invalidParam("host", "open-host-connection needs a host name. Run 'tuios hosts' to see the configured hosts.")
	}
	if p.Host == federation.LocalHostName {
		return nil, invalidParam("host", "host "+echoName(p.Host)+" is this machine. Connect to the daemon socket directly.")
	}
	if verr := d.checkHostParam(p.Host); verr != nil {
		return nil, verr
	}

	hostKey := hostAgentKey(p.Host)
	d.agentNote(cs, p.SSHAuthSock, hostKey)

	ctx, cancel := context.WithTimeout(d.ctx, federationVerbBudget)
	defer cancel()
	open := federation.StreamOpen{Command: !p.Attach && !p.HalfClose, Human: d.mayActAsHuman(cs) && !d.rig, HalfClose: p.HalfClose, Attach: p.Attach && !p.HalfClose}
	if !open.Human {
		if open.Pane, open.PaneAgent = d.statedPane(cs); open.Pane != "" {
			open.Key = d.linkKeyFor(p.Host)
		}
	}
	conn, err := d.federation.OpenConnectionAs(ctx, p.Host, open)
	if err != nil {
		return nil, hostConnectionError(p.Host, err)
	}

	var report federation.HostReport
	for _, r := range d.federation.Reports(ctx) {
		if r.Host == p.Host {
			report = r
			break
		}
	}

	LogBasic("Client %s connected through to host %s", cs.clientID, p.Host)
	cs.abandon = func() { _ = conn.Close() }
	if p.HalfClose {
		cs.takeover = func(br *bufio.Reader) {
			d.relayHalfClose(cs, br, conn)
			LogBasic("Client %s left host %s", cs.clientID, p.Host)
		}
		return map[string]any{
			"type":           "host_connection",
			"host":           p.Host,
			"daemon_version": report.DaemonVersion,
			"protocol":       report.Protocol,
		}, nil
	}
	attach := p.Attach
	cs.takeover = func(br *bufio.Reader) {
		var relay *hostRelay
		if attach {
			relay = d.hostRelays.add(p.Host, cs.conn)
			defer d.hostRelays.end(relay)
		}
		d.relayHostConnection(cs, br, conn, relay, func() {
			if attach {
				d.federation.CheckInput(p.Host)
			}
			d.agentNote(cs, p.SSHAuthSock, hostKey)
		})
		LogBasic("Client %s left host %s", cs.clientID, p.Host)
	}
	return map[string]any{
		"type":           "host_connection",
		"host":           p.Host,
		"daemon_version": report.DaemonVersion,
		"protocol":       report.Protocol,
	}, nil
}

func hostConnectionError(host string, err error) *verbError {
	if refused, ok := errors.AsType[*federation.RefusedError](err); ok {
		return verbErrParam(ErrVerbHostRefused, refused.Error(), "host", "The host is up. Close a connection to it, then try again.")
	}
	if down, ok := errors.AsType[*federation.UnreachableError](err); ok && down.Status == federation.StatusReconnecting {
		return newVerbError(ErrVerbHostUnreachable, "The link to "+host+" is down. Try again after it reconnects.")
	}
	if down, ok := errors.AsType[*federation.UnreachableError](err); ok && down.Status == federation.StatusNoDaemon {
		return verbErrParamCmd(ErrVerbHostUnreachable, "The tuios daemon on "+host+" is not running.", "host",
			"tuios hosts test "+host+" --start", "Start the daemon on the host and try again.")
	}
	message, code := federationErrorText(err)
	if errors.Is(err, context.DeadlineExceeded) {
		message = fmt.Sprintf("The link to %s did not come up in %d seconds.", host, int(federationVerbBudget.Seconds()))
	}
	hint := &VerbHint{
		Param:   "host",
		Command: "tuios hosts",
		Detail:  "The listing says why the host is not up. Nothing is queued for a host that is down.",
	}
	if code == ErrVerbUnknownHost {
		hint.Detail = "A host name is matched exactly. Nothing is guessed, so a near miss cannot reach the wrong machine."
	}
	return hintedVerbError(code, message, hint)
}

func (d *Daemon) relayHostConnection(cs *connState, br *bufio.Reader, remote io.ReadWriteCloser, relay *hostRelay, onInput func()) {
	conn := cs.conn
	_ = conn.SetReadDeadline(time.Time{})
	_ = conn.SetWriteDeadline(time.Time{})

	done := make(chan struct{})
	var clientLeft atomic.Bool
	go func() {
		defer close(done)
		_, _ = io.Copy(remote, &usedReader{r: br, every: time.Second, used: onInput})
		clientLeft.Store(true)
		_ = remote.Close()
	}()
	go func() {
		select {
		case <-d.ctx.Done():
		case <-cs.done:
			clientLeft.Store(true)
		case <-done:
			return
		}
		_ = remote.Close()
		_ = conn.Close()
	}()
	_, cerr := io.Copy(conn, remote)
	relay.awaitClient(done)
	if note := relayLossNote(cs.clientID, cerr, clientLeft.Load()); note != "" {
		LogBasic("%s", note)
	}
	_ = conn.Close()
	<-done
}

func relayLossNote(clientID string, err error, clientLeft bool) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, federation.ErrStreamStalled):
		return "Client " + clientID + " stopped reading its connection to a host for too long and the stream was dropped. The link is still up."
	case clientLeft:
		return ""
	default:
		return "Client " + clientID + " lost its connection to a host: " + err.Error()
	}
}

type usedReader struct {
	r       io.Reader
	every   time.Duration
	used    func()
	last    time.Time
	pending atomic.Bool

	started, json bool
	head          [6]byte
	have          int
	skip          uint32
}

func (u *usedReader) Read(b []byte) (int, error) {
	n, err := u.r.Read(b)
	if n > 0 && u.used != nil && u.scan(b[:n]) {
		now := time.Now()
		if wait := u.every - now.Sub(u.last); wait <= 0 {
			u.last = now
			u.used()
		} else if u.pending.CompareAndSwap(false, true) {
			time.AfterFunc(wait, func() {
				u.pending.Store(false)
				u.used()
			})
		}
	}
	return n, err
}

func (u *usedReader) scan(p []byte) bool {
	if !u.started {
		u.started = true
		u.json = p[0] == '{'
	}
	if u.json {
		return true
	}
	found := false
	for len(p) > 0 {
		if u.skip > 0 {
			k := min(uint32(len(p)), u.skip)
			p = p[k:]
			u.skip -= k
			continue
		}
		k := copy(u.head[u.have:], p)
		u.have += k
		p = p[k:]
		if u.have < len(u.head) {
			break
		}
		u.have = 0
		if MessageType(u.head[4]) == MsgInput {
			found = true
		}
		if length := binary.BigEndian.Uint32(u.head[:4]); length > 2 {
			u.skip = length - 2
		}
	}
	return found
}

func (d *Daemon) relayHalfClose(cs *connState, br *bufio.Reader, remote io.ReadWriteCloser) {
	conn := cs.conn
	_ = conn.SetReadDeadline(time.Time{})
	_ = conn.SetWriteDeadline(time.Time{})
	stop := make(chan struct{})
	go func() {
		select {
		case <-d.ctx.Done():
		case <-cs.done:
		case <-stop:
			return
		}
		_ = remote.Close()
		_ = conn.Close()
	}()
	spliceHalfClose(conn, br, remote)
	close(stop)
}

func spliceHalfClose(a io.ReadWriteCloser, ar io.Reader, b io.ReadWriteCloser) {
	var wg sync.WaitGroup
	wg.Add(2)
	half := func(dst io.ReadWriteCloser, src io.Reader, srcConn io.ReadWriteCloser) {
		defer wg.Done()
		_, err := io.Copy(dst, src)
		if err == nil && endedOnPurpose(srcConn) {
			if cw, ok := dst.(interface{ CloseWrite() error }); ok && cw.CloseWrite() == nil {
				return
			}
		}
		_ = a.Close()
		_ = b.Close()
	}
	go half(b, ar, a)
	go half(a, b, b)
	wg.Wait()
	_ = a.Close()
	_ = b.Close()
}

// SpliceHalfClose copies a and b both ways until both directions end, and
// passes on a half-close from one to the other.
func SpliceHalfClose(a, b io.ReadWriteCloser) { spliceHalfClose(a, a, b) }

func endedOnPurpose(c io.ReadWriteCloser) bool {
	if s, ok := c.(interface{ PeerWriteClosed() bool }); ok {
		return s.PeerWriteClosed()
	}
	return true
}
