//go:build darwin

package session

import (
	"context"
	"encoding/binary"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/Gaurav-Gosain/tuios/internal/childproc"
)

const portsSupported = true

const portsCommandTimeout = time.Second

const (
	sysProcInfo         = 336
	procInfoListPids    = 1
	procAllPIDs         = 1
	procInfoPidInfo     = 2
	procInfoPidFdInfo   = 3
	procPPIDOnly        = 6
	procPidListFds      = 1
	procPidFdSocketInfo = 3
	proxFdTypeSocket    = 2
	socketFdInfoSize    = 792
	sockInfoTCP         = 2
	tcpStateListen      = 1
	sockFdKindOff       = 256
	sockFdLportOff      = 268
	sockFdVflagOff      = 288
	sockFdLaddrOff      = 312
	sockFdStateOff      = 344
	procListMax         = 4096
	procFdMax           = 16384
)

func procInfo(call, pid, flavor int, arg uint64, buf []byte) (int, error) {
	var p unsafe.Pointer
	if len(buf) > 0 {
		p = unsafe.Pointer(&buf[0])
	}
	r, _, e := unix.Syscall6(sysProcInfo, uintptr(call), uintptr(pid), uintptr(flavor), uintptr(arg), uintptr(p), uintptr(len(buf))) //nolint:staticcheck // libproc has no Go binding; this is the call proc_pidinfo makes
	if e != 0 {
		return 0, e
	}
	return int(r), nil
}

func childPIDs(pid int) []int { return listPIDs(procPPIDOnly, pid) }

func listPIDs(flavor, arg int) []int {
	buf := make([]byte, 4*256)
	for {
		n, err := procInfo(procInfoListPids, flavor, arg, 0, buf)
		if err != nil {
			return nil
		}
		if n < len(buf) || len(buf) >= 4*procListMax {
			out := make([]int, 0, n/4)
			for i := 0; i+4 <= n; i += 4 {
				if c := int(int32(binary.LittleEndian.Uint32(buf[i:]))); c > 0 {
					out = append(out, c)
				}
			}
			return out
		}
		buf = make([]byte, 2*len(buf))
	}
}

func paneTrees(roots map[int]paneProc) map[int]paneProc {
	if _, err := procInfo(procInfoListPids, procPPIDOnly, 1, 0, make([]byte, 4)); err != nil {
		return paneTreesPS(roots)
	}
	return walkProcTree(roots, childPIDs)
}

func paneTreesPS(roots map[int]paneProc) map[int]paneProc {
	ctx, cancel := context.WithTimeout(context.Background(), portsCommandTimeout)
	defer cancel()
	out, err := childproc.CommandContext(ctx, "ps", "-axo", "pid=,ppid=").Output()
	if err != nil {
		return roots
	}
	kids := map[int][]int{}
	for line := range strings.Lines(string(out)) {
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}
		pid, err1 := strconv.Atoi(f[0])
		ppid, err2 := strconv.Atoi(f[1])
		if err1 == nil && err2 == nil {
			kids[ppid] = append(kids[ppid], pid)
		}
	}
	return walkProcTree(roots, func(pid int) []int { return kids[pid] })
}

func listenFingerprint() (uint64, bool) { return 0, false }

func listenAddrs(port int) []string {
	all := map[int]paneProc{}
	for _, pid := range listPIDs(procAllPIDs, 0) {
		all[pid] = paneProc{}
	}
	var addrs []string
	for _, h := range listeningSockets(all) {
		if h.port == port {
			addrs = append(addrs, h.addr)
		}
	}
	return addrs
}

func listeningSockets(owner map[int]paneProc) []listenHit {
	if len(owner) == 0 {
		return nil
	}
	hits, ok := listeningSocketsLibproc(owner)
	if ok {
		return hits
	}
	return listeningSocketsLsof(owner)
}

func listeningSocketsLibproc(owner map[int]paneProc) ([]listenHit, bool) {
	var hits []listenHit
	fds := make([]byte, 8*256)
	info := make([]byte, socketFdInfoSize)
	for pid := range owner {
		n, err := procInfo(procInfoPidInfo, pid, procPidListFds, 0, fds)
		for err == nil && n == len(fds) && len(fds) < 8*procFdMax {
			fds = make([]byte, 2*len(fds))
			n, err = procInfo(procInfoPidInfo, pid, procPidListFds, 0, fds)
		}
		if err != nil {
			continue
		}
		comm := ""
		for i := 0; i+8 <= n; i += 8 {
			if binary.LittleEndian.Uint32(fds[i+4:]) != proxFdTypeSocket {
				continue
			}
			fd := uint64(binary.LittleEndian.Uint32(fds[i:]))
			m, err := procInfo(procInfoPidFdInfo, pid, procPidFdSocketInfo, fd, info)
			if err != nil {
				continue
			}
			if m != socketFdInfoSize {
				return nil, false
			}
			h, ok := parseSocketFdInfo(info)
			if !ok {
				continue
			}
			if comm == "" {
				comm = procComm(pid)
			}
			h.pid, h.comm = pid, comm
			hits = append(hits, h)
		}
	}
	return hits, true
}

func parseSocketFdInfo(b []byte) (listenHit, bool) {
	if len(b) < socketFdInfoSize ||
		binary.LittleEndian.Uint32(b[sockFdKindOff:]) != sockInfoTCP ||
		binary.LittleEndian.Uint32(b[sockFdStateOff:]) != tcpStateListen {
		return listenHit{}, false
	}
	port := int(binary.BigEndian.Uint16(b[sockFdLportOff:]))
	var addr netip.Addr
	if b[sockFdVflagOff]&0x2 != 0 {
		addr = netip.AddrFrom16([16]byte(b[sockFdLaddrOff : sockFdLaddrOff+16])).Unmap()
	} else {
		addr = netip.AddrFrom4([4]byte(b[sockFdLaddrOff+12 : sockFdLaddrOff+16]))
	}
	return listenHit{port: port, addr: addr.String()}, port > 0
}

func procComm(pid int) string {
	k, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return ""
	}
	return unix.ByteSliceToString(k.Proc.P_comm[:])
}

func listeningSocketsLsof(owner map[int]paneProc) []listenHit {
	pids := make([]string, 0, len(owner))
	for pid := range owner {
		pids = append(pids, strconv.Itoa(pid))
	}
	ctx, cancel := context.WithTimeout(context.Background(), portsCommandTimeout)
	defer cancel()
	out, _ := childproc.CommandContext(ctx, "lsof", "-nP", "-a", "-iTCP", "-sTCP:LISTEN", "-Fpcn", "-p", strings.Join(pids, ",")).Output()
	return parseLsofListen(string(out))
}

func parseLsofListen(out string) []listenHit {
	var hits []listenHit
	pid, comm := 0, ""
	for line := range strings.Lines(out) {
		line = strings.TrimRight(line, "\n")
		if line == "" {
			continue
		}
		switch line[0] {
		case 'p':
			pid, _ = strconv.Atoi(line[1:])
			comm = ""
		case 'c':
			comm = line[1:]
		case 'n':
			host, port, err := net.SplitHostPort(line[1:])
			if err != nil || pid == 0 {
				continue
			}
			n, err := strconv.Atoi(port)
			if err != nil {
				continue
			}
			if host == "*" {
				host = "0.0.0.0"
			}
			hits = append(hits, listenHit{pid: pid, port: n, addr: host, comm: comm})
		}
	}
	return hits
}
