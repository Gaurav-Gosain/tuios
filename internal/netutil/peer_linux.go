package netutil

import (
	"encoding/binary"
	"encoding/hex"
	"net"
	"os"
	"strconv"
	"strings"
)

// PeerIsUs reports whether the program at the other end of a loopback TCP
// connection runs as this user. A forward closes a connection from another
// user at once, so another account on this machine cannot reach the far port.
func PeerIsUs(c net.Conn) bool {
	peer, ok1 := c.RemoteAddr().(*net.TCPAddr)
	us, ok2 := c.LocalAddr().(*net.TCPAddr)
	if !ok1 || !ok2 {
		return false
	}
	var owners []string
	for _, table := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		data, err := os.ReadFile(table)
		if err != nil {
			continue
		}
		owners = append(owners, socketOwners(string(data), peer, us)...)
	}
	return len(owners) == 1 && owners[0] == strconv.Itoa(os.Getuid())
}

var liveTCPStates = map[string]bool{"01": true, "02": true, "03": true, "04": true, "05": true, "08": true, "09": true, "0B": true}

func socketOwners(table string, local, remote *net.TCPAddr) []string {
	var out []string
	lines := strings.Split(table, "\n")
	for _, line := range lines[1:] {
		f := strings.Fields(line)
		if len(f) < 8 || !liveTCPStates[f[3]] {
			continue
		}
		if procAddrIs(f[1], local) && procAddrIs(f[2], remote) {
			out = append(out, f[7])
		}
	}
	return out
}

func procAddrIs(s string, a *net.TCPAddr) bool {
	ip, port, ok := parseProcAddr(s)
	return ok && port == a.Port && ip.Equal(a.IP)
}

func parseProcAddr(s string) (net.IP, int, bool) {
	h, p, ok := strings.Cut(s, ":")
	if !ok {
		return nil, 0, false
	}
	b, err := hex.DecodeString(h)
	if err != nil || (len(b) != 4 && len(b) != 16) {
		return nil, 0, false
	}
	ip := make(net.IP, len(b))
	for i := 0; i+4 <= len(b); i += 4 {
		w := binary.BigEndian.Uint32(b[i:])
		var host [4]byte
		binary.NativeEndian.PutUint32(host[:], w)
		copy(ip[i:], host[:])
	}
	port, err := strconv.ParseInt(p, 16, 32)
	if err != nil {
		return nil, 0, false
	}
	return ip, int(port), true
}
