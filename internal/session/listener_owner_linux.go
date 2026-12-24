package session

import (
	"net"

	"golang.org/x/sys/unix"
)

func claimListener(l net.Listener) error {
	ul, ok := l.(*net.UnixListener)
	if !ok {
		return nil
	}
	raw, err := ul.SyscallConn()
	if err != nil {
		return err
	}
	var lerr error
	if err := raw.Control(func(fd uintptr) { lerr = unix.Listen(int(fd), unix.SOMAXCONN) }); err != nil {
		return err
	}
	return lerr
}
