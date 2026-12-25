package session

import (
	"context"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

const (
	portAcceptWait    = 20 * time.Second
	portAcceptMisses  = 3
	portAcceptMinPoll = time.Millisecond
	portAcceptMaxPoll = 100 * time.Millisecond
)

type peerState int

const (
	peerGone peerState = iota
	peerWaits
	peerOpen
	peerUnknown
)

type peerSocket struct {
	server, client netip.AddrPort
	inode          uint64
}

type panePeer int

const (
	peerOfPane panePeer = iota
	peerElsewhere
	peerNotAccepted
)

func (d *Daemon) paneAccepted(ctx context.Context, c net.Conn, likely []int) panePeer {
	server, ok1 := addrPortOf(c.RemoteAddr())
	client, ok2 := addrPortOf(c.LocalAddr())
	if !ok1 || !ok2 {
		return peerElsewhere
	}
	misses := 0
	for poll := portAcceptMinPoll; ; poll = min(2*poll, portAcceptMaxPoll) {
		s, state := peerOf(server, client)
		if (state == peerOpen || state == peerUnknown) && d.paneHolds(s, likely) {
			return peerOfPane
		}
		if state == peerOpen || state == peerGone {
			if misses++; misses == portAcceptMisses {
				return peerElsewhere
			}
		}
		select {
		case <-ctx.Done():
			return peerNotAccepted
		case <-time.After(poll):
		}
	}
}

func (d *Daemon) paneHolds(s peerSocket, likely []int) bool {
	holds := func(pid int) bool {
		return holdsSocket(pid, s) && d.paneProcess(pid) && holdsSocket(pid, s)
	}
	found := false
	for _, item := range likely {
		if holds(item) {
			found = true
			break
		}
	}
	if found {
		return true
	}
	for pid := range paneTrees(d.paneRoots()) {
		if holds(pid) {
			return true
		}
	}
	return false
}

func (p *PTY) livePID() int {
	pid := p.ShellPID()
	if pid <= 0 || p.IsExited() {
		return 0
	}
	if start, ok := processStartTime(pid); ok && start != p.procStart {
		return 0
	}
	return pid
}

func (d *Daemon) paneProcess(pid int) bool {
	w := d.spawnRootOf(pid, 0, true)
	return w.found && w.root.kind == spawnPane
}

func addrPortOf(a net.Addr) (netip.AddrPort, bool) {
	tcp, ok := a.(*net.TCPAddr)
	if !ok {
		return netip.AddrPort{}, false
	}
	ap := tcp.AddrPort()
	return netip.AddrPortFrom(ap.Addr().Unmap().WithZone(""), ap.Port()), true
}

const (
	tcpEstablished = "01"
	tcpCloseWait   = "08"
)

func parseProcNetPeer(data string, server, client netip.AddrPort) (uint64, peerState) {
	for line := range strings.Lines(data) {
		f := strings.Fields(line)
		if len(f) < 10 {
			continue
		}
		if local, ok := procNetAddrPort(f[1]); !ok || local != server {
			continue
		}
		if remote, ok := procNetAddrPort(f[2]); !ok || remote != client {
			continue
		}
		inode, err := strconv.ParseUint(f[9], 10, 64)
		switch {
		case err != nil:
			return 0, peerGone
		case inode != 0:
			return inode, peerOpen
		case f[3] == tcpEstablished || f[3] == tcpCloseWait:
			return 0, peerWaits
		}
		return 0, peerGone
	}
	return 0, peerGone
}

func procNetAddrPort(s string) (netip.AddrPort, bool) {
	host, portHex, ok := strings.Cut(s, ":")
	if !ok {
		return netip.AddrPort{}, false
	}
	port, err := strconv.ParseUint(portHex, 16, 16)
	if err != nil {
		return netip.AddrPort{}, false
	}
	text, ok := procNetAddr(host)
	if !ok {
		return netip.AddrPort{}, false
	}
	addr, err := netip.ParseAddr(text)
	return netip.AddrPortFrom(addr, uint16(port)), err == nil
}
