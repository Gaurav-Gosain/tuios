//go:build linux

package session

import (
	"hash/fnv"
	"os"
	"slices"
	"strconv"
	"strings"
)

const portsSupported = true

func paneTrees(roots map[int]paneProc) map[int]paneProc {
	return walkProcTree(roots, readChildren)
}

func listenFingerprint() (uint64, bool) {
	var ids []uint64
	read := false
	for _, name := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		data, err := os.ReadFile(name)
		if err != nil {
			continue
		}
		read = true
		for _, l := range parseProcNetTCP(string(data)) {
			ids = append(ids, l.inode)
		}
	}
	if !read {
		return 0, false
	}
	return listenFingerprintOf(ids), true
}

func listenFingerprintOf(ids []uint64) uint64 {
	slices.Sort(ids)
	h := fnv.New64a()
	var b [8]byte
	for _, id := range ids {
		for i := range b {
			b[i] = byte(id >> (8 * i))
		}
		_, _ = h.Write(b[:])
	}
	return h.Sum64()
}

func listenAddrs(port int) []string {
	var addrs []string
	for _, name := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		data, err := os.ReadFile(name)
		if err != nil {
			continue
		}
		for _, l := range parseProcNetTCP(string(data)) {
			if l.port == port {
				addrs = append(addrs, l.addr)
			}
		}
	}
	return addrs
}

func listeningSockets(owner map[int]paneProc) []listenHit {
	byInode := map[uint64]procNetListen{}
	for _, name := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		data, err := os.ReadFile(name)
		if err != nil {
			continue
		}
		for _, l := range parseProcNetTCP(string(data)) {
			byInode[l.inode] = l
		}
	}
	if len(byInode) == 0 {
		return nil
	}
	var hits []listenHit
	for pid := range owner {
		dir := "/proc/" + strconv.Itoa(pid) + "/fd"
		fds, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		comm := ""
		for _, fd := range fds {
			link, err := os.Readlink(dir + "/" + fd.Name())
			if err != nil || !strings.HasPrefix(link, "socket:[") {
				continue
			}
			inode, err := strconv.ParseUint(strings.TrimSuffix(link[len("socket:["):], "]"), 10, 64)
			if err != nil {
				continue
			}
			l, ok := byInode[inode]
			if !ok {
				continue
			}
			if comm == "" {
				b, _ := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/comm")
				comm = strings.TrimSpace(string(b))
			}
			hits = append(hits, listenHit{pid: pid, port: l.port, addr: l.addr, comm: comm})
		}
	}
	return hits
}
