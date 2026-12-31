package transport

import (
	"encoding/binary"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	tcpInfoRoom     = 512
	tcpInfoLastRecv = 52
	tcpInfoRTT      = 68
)

func lookTCP(fd int, _ *uint64, _ uint64, since time.Duration) tcpLook {
	var b [tcpInfoRoom]byte
	n := uint32(len(b))
	_, _, errno := unix.Syscall6(unix.SYS_GETSOCKOPT, uintptr(fd), unix.IPPROTO_TCP, unix.TCP_INFO, uintptr(unsafe.Pointer(&b[0])), uintptr(unsafe.Pointer(&n)), 0)
	if errno != 0 || n < tcpInfoRTT+4 {
		return tcpLook{}
	}
	at := func(off int) time.Duration {
		return time.Duration(binary.NativeEndian.Uint32(b[off:])) * time.Microsecond
	}
	return tcpLook{ok: true, heard: at(tcpInfoLastRecv) < since, rtt: at(tcpInfoRTT)}
}
