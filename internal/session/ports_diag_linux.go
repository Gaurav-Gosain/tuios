//go:build linux

package session

import (
	"encoding/binary"
	"errors"
	"net/netip"
	"os"
	"sync/atomic"

	"golang.org/x/sys/unix"
)

const (
	diagHeaderLen  = unix.SizeofNlMsghdr
	diagRequestLen = diagHeaderLen + 56
	diagSocketLen  = 72
	diagReadLen    = 32 << 10
	diagListen     = 10
)

var (
	errDiagShort   = errors.New("short socket listing from the kernel")
	errDiagChanged = errors.New("socket listing changed while the kernel wrote it")
)

type listenFamily struct {
	family uint8
	proc   string
	noDiag atomic.Bool
}

var listenFamilies = [...]*listenFamily{
	{family: unix.AF_INET, proc: "/proc/net/tcp"},
	{family: unix.AF_INET6, proc: "/proc/net/tcp6"},
}

// listenRows lists the listening TCP sockets of this network namespace, and
// says whether the kernel gave a listing at all.
func listenRows() (rows []procNetListen, read bool) {
	for _, f := range listenFamilies {
		got, ok := f.rows()
		rows, read = append(rows, got...), read || ok
	}
	return rows, read
}

// rows asks sock_diag for the listening sockets only. To write /proc/net/tcp
// the kernel walks its table of all connections, which has hundreds of
// thousands of buckets on a large machine, also when few are in use. A kernel
// that refuses is not asked again, because each request can start modprobe.
func (f *listenFamily) rows() ([]procNetListen, bool) {
	if !f.noDiag.Load() {
		rows, err := diagListenRows(f.family)
		if err == nil {
			return rows, true
		}
		if !errors.Is(err, errDiagChanged) {
			f.noDiag.Store(true)
		}
	}
	data, err := os.ReadFile(f.proc)
	if err != nil {
		return nil, false
	}
	return parseProcNetTCP(string(data)), true
}

func diagListenRows(family uint8) ([]procNetListen, error) {
	fd, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, unix.NETLINK_SOCK_DIAG)
	if err != nil {
		return nil, err
	}
	defer func() { _ = unix.Close(fd) }()
	if err := unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &unix.Timeval{Sec: 1}); err != nil {
		return nil, err
	}
	var req [diagRequestLen]byte
	binary.NativeEndian.PutUint32(req[0:], diagRequestLen)
	binary.NativeEndian.PutUint16(req[4:], unix.SOCK_DIAG_BY_FAMILY)
	binary.NativeEndian.PutUint16(req[6:], unix.NLM_F_REQUEST|unix.NLM_F_DUMP)
	req[diagHeaderLen], req[diagHeaderLen+1] = family, unix.IPPROTO_TCP
	binary.NativeEndian.PutUint32(req[diagHeaderLen+4:], 1<<diagListen)
	if err := unix.Sendto(fd, req[:], 0, &unix.SockaddrNetlink{Family: unix.AF_NETLINK}); err != nil {
		return nil, err
	}
	var rows []procNetListen
	buf := make([]byte, diagReadLen)
	for {
		n, _, flags, _, err := unix.Recvmsg(fd, buf, nil, 0)
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			return nil, err
		}
		if flags&unix.MSG_TRUNC != 0 || n == 0 {
			return nil, errDiagShort
		}
		var done bool
		if rows, done, err = appendDiagRows(rows, buf[:n]); err != nil || done {
			return rows, err
		}
	}
}

func appendDiagRows(rows []procNetListen, b []byte) (_ []procNetListen, done bool, _ error) {
	for len(b) > 0 {
		if len(b) < diagHeaderLen {
			return nil, false, errDiagShort
		}
		size := int(binary.NativeEndian.Uint32(b))
		if size < diagHeaderLen || size > len(b) {
			return nil, false, errDiagShort
		}
		body := b[diagHeaderLen:size]
		if binary.NativeEndian.Uint16(b[6:])&unix.NLM_F_DUMP_INTR != 0 {
			return nil, false, errDiagChanged
		}
		switch binary.NativeEndian.Uint16(b[4:]) {
		case unix.NLMSG_DONE:
			return rows, true, nil
		case unix.NLMSG_ERROR:
			if len(body) < 4 {
				return nil, false, errDiagShort
			}
			return nil, false, unix.Errno(-int32(binary.NativeEndian.Uint32(body)))
		case unix.SOCK_DIAG_BY_FAMILY:
			if len(body) < diagSocketLen {
				return nil, false, errDiagShort
			}
			if row, ok := diagRow(body); ok {
				rows = append(rows, row)
			}
		}
		b = b[min((size+3)&^3, len(b)):]
	}
	return rows, false, nil
}

func diagRow(m []byte) (procNetListen, bool) {
	inode := uint64(binary.NativeEndian.Uint32(m[68:]))
	if m[1] != diagListen || inode == 0 {
		return procNetListen{}, false
	}
	size := 4
	if m[0] == unix.AF_INET6 {
		size = 16
	}
	ip, _ := netip.AddrFromSlice(m[8 : 8+size])
	return procNetListen{addr: ip.Unmap().String(), port: int(binary.BigEndian.Uint16(m[4:])), inode: inode}, true
}
