package session

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"slices"
	"strconv"
	"syscall"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

// ErrVerbPortClosed reports a port that nothing on this machine's loopback
// answers on.
const ErrVerbPortClosed = "port_closed"

// ErrVerbPortUnreachable reports a port that did not answer for another
// reason: the dial timed out, or a firewall or a security policy refused it.
const ErrVerbPortUnreachable = "port_unreachable"

const portConnectDialTimeout = 5 * time.Second

func portVerbs() map[string]verbEntry {
	return buildVerbMap([]verbDef{
		{name: "port-connect", scope: scopeDeny, link: needPreview, params: "*port:int", returns: "port:int;address", stream: "*", handler: (*Daemon).verbPortConnect},
	})
}

func (d *Daemon) verbPortConnect(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Port int `json:"port"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if p.Port < 1 || p.Port > 65535 {
		return nil, invalidParam("port", "port must be a number from 1 to 65535.")
	}
	if cs.viaLink && !d.linkPolicy(cs).Allows(config.LinkAllowOpen) {
		tcp, addr, verr := d.dialPanePort(p.Port)
		if verr != nil {
			return nil, verr
		}
		return d.portConnected(cs, p.Port, tcp, addr), nil
	}
	tcp, addr, err := dialLoopback(d.ctx, p.Port)
	if err != nil {
		if connRefused(err) {
			return nil, newVerbError(ErrVerbPortClosed, "Nothing listens on port "+strconv.Itoa(p.Port)+" on this machine.")
		}
		return nil, newVerbError(ErrVerbPortUnreachable, "Port "+strconv.Itoa(p.Port)+" on this machine did not answer: "+err.Error())
	}
	return d.portConnected(cs, p.Port, tcp, addr), nil
}

func (d *Daemon) portConnected(cs *connState, port int, tcp net.Conn, addr string) map[string]any {
	LogBasic("Client %s connected to port %d on this machine", cs.clientID, port)
	cs.takeover = func(br *bufio.Reader) {
		d.relayPort(cs, br, tcp)
	}
	cs.abandon = func() { _ = tcp.Close() }
	return map[string]any{"type": "port", "port": port, "address": addr}
}

func (d *Daemon) dialPanePort(port int) (net.Conn, string, *verbError) {
	if !portsSupported {
		return nil, "", newVerbError(ErrVerbPortUnreachable, "tuios cannot tell which program has a port on this system. Only a machine with open in allow can connect to a port here.")
	}
	dialer := net.Dialer{Timeout: portConnectDialTimeout}
	ctx, cancel := context.WithTimeout(d.ctx, portAcceptWait)
	defer cancel()
	waits := false
	for host, pids := range d.panePortListeners(port) {
		c, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
		if err != nil {
			continue
		}
		switch d.paneAccepted(ctx, c, pids) {
		case peerOfPane:
			return c, host, nil
		case peerNotAccepted:
			waits = true
		case peerElsewhere:
		}
		_ = c.Close()
	}
	if waits {
		return nil, "", newVerbError(ErrVerbPortUnreachable, "The program on port "+strconv.Itoa(port)+" does not accept the connection. Wait until it is ready, then try again.")
	}
	return nil, "", newVerbError(ErrVerbPortClosed, "No program in a pane listens on port "+strconv.Itoa(port)+" on this machine.")
}

func (d *Daemon) panePortListeners(port int) map[string][]int {
	pids := map[int]paneProc{}
	for _, r := range d.readPorts() {
		if r.Port == port && d.paneProcess(r.PID) {
			pids[r.PID] = paneProc{}
		}
	}
	if hosts := panePortHosts(port, listeningSockets(pids)); len(hosts) > 0 {
		return hosts
	}
	var hits []listenHit
	for _, r := range d.readPortsSince(time.Now()) {
		hits = append(hits, listenHit{pid: r.PID, port: r.Port, addr: r.Addr})
	}
	return panePortHosts(port, hits)
}

func panePortHosts(port int, panes []listenHit) map[string][]int {
	hosts := map[string][]int{}
	for host, takes := range map[string][]string{"127.0.0.1": {"127.0.0.1", "0.0.0.0", "::"}, "::1": {"::1", "::"}} {
		for _, h := range panes {
			if h.port == port && slices.Contains(takes, h.addr) {
				hosts[host] = append(hosts[host], h.pid)
			}
		}
	}
	return hosts
}

func connRefused(err error) bool {
	if errno, ok := errors.AsType[syscall.Errno](err); ok {
		return errno == syscall.ECONNREFUSED || errno == 10061
	}
	return false
}

func dialLoopback(ctx context.Context, port int) (net.Conn, string, error) {
	dialer := net.Dialer{Timeout: portConnectDialTimeout}
	var first error
	for _, host := range []string{"127.0.0.1", "::1"} {
		c, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
		if err == nil {
			return c, host, nil
		}
		if first == nil {
			first = err
		}
	}
	return nil, "", first
}

func (d *Daemon) relayPort(cs *connState, br *bufio.Reader, tcp net.Conn) {
	d.relayHalfClose(cs, br, tcp)
}
