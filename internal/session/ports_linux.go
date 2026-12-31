//go:build linux

package session

import (
	"hash/fnv"
	"net/netip"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
)

const portsSupported = true

func paneTrees(roots map[int]paneProc) map[int]paneProc {
	return walkProcTree(roots, readChildren)
}

func listenFingerprint() (uint64, bool) {
	rows, read := listenRows()
	if !read {
		return 0, false
	}
	ids := make([]uint64, len(rows))
	for i, l := range rows {
		ids[i] = l.inode
	}
	return listenFingerprintOf(ids), true
}

func listenFingerprintOf(ids []uint64) uint64 {
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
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

func peerOf(server, client netip.AddrPort) (peerSocket, peerState) {
	s := peerSocket{server: server, client: client}
	for _, name := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		data, err := os.ReadFile(name)
		if err != nil {
			continue
		}
		inode, state := parseProcNetPeer(string(data), server, client)
		if state != peerGone {
			s.inode = inode
			return s, state
		}
	}
	return s, peerGone
}

func holdsSocket(pid int, s peerSocket) bool {
	dir := "/proc/" + strconv.Itoa(pid) + "/fd"
	fds, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	want := "socket:[" + strconv.FormatUint(s.inode, 10) + "]"
	return slices.ContainsFunc(fds, func(fd os.DirEntry) bool {
		link, err := os.Readlink(dir + "/" + fd.Name())
		return err == nil && link == want
	})
}

func listeningSockets(owner map[int]paneProc) []listenHit {
	rows, _ := listenRows()
	if len(rows) == 0 {
		return nil
	}
	byInode := make(map[uint64]procNetListen, len(rows))
	for _, l := range rows {
		byInode[l.inode] = l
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
