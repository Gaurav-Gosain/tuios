package transport

import (
	"time"

	"golang.org/x/sys/unix"
)

func lookTCP(fd int, mark *uint64, put uint64, _ time.Duration) tcpLook {
	in, err := unix.GetsockoptTCPConnectionInfo(fd, unix.IPPROTO_TCP, unix.TCP_CONNECTION_INFO)
	if err != nil {
		return tcpLook{}
	}
	acked := put - min(uint64(in.Snd_sbbytes), put)
	last := *mark
	*mark = in.Rxpackets + acked
	return tcpLook{ok: true, heard: *mark != last, acked: acked, rtt: time.Duration(in.Srtt) * time.Millisecond}
}
