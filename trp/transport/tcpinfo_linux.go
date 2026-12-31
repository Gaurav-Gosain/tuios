package transport

import (
	"time"

	"golang.org/x/sys/unix"
)

func lookTCP(fd int, mark *uint64, _ uint64, _ time.Duration) tcpLook {
	in, err := unix.GetsockoptTCPInfo(fd, unix.IPPROTO_TCP, unix.TCP_INFO)
	if err != nil || in.Segs_in == 0 {
		return tcpLook{}
	}
	last := *mark
	*mark = uint64(in.Segs_in)
	return tcpLook{ok: true, heard: *mark != last, acked: in.Bytes_acked, rtt: time.Duration(in.Rtt) * time.Microsecond}
}
