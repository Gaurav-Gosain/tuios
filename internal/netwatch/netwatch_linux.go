// Package netwatch says when this machine gets a way out to other networks: at a
// wake from sleep, a change of Wi-Fi, a cable or a VPN.
package netwatch

import (
	"context"
	"encoding/binary"
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// Watch calls up each time a default route is added, until ctx ends. It waits
// in the kernel and uses no timer. It returns at once on a system that does not
// let it listen.
func Watch(ctx context.Context, up func()) {
	fd, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_RAW|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, unix.NETLINK_ROUTE)
	if err != nil {
		return
	}
	if err := unix.Bind(fd, &unix.SockaddrNetlink{
		Family: unix.AF_NETLINK,
		Groups: unix.RTMGRP_IPV4_ROUTE | unix.RTMGRP_IPV6_ROUTE,
	}); err != nil {
		_ = unix.Close(fd)
		return
	}
	f := os.NewFile(uintptr(fd), "netlink")
	defer context.AfterFunc(ctx, func() { _ = f.Close() })()
	defer func() { _ = f.Close() }()
	buf := make([]byte, 32<<10)
	for {
		n, err := f.Read(buf)
		switch {
		case ctx.Err() != nil:
			return
		case errors.Is(err, unix.ENOBUFS):
			up()
		case err != nil:
			return
		case addsDefaultRoute(buf[:n]):
			up()
		}
	}
}

func addsDefaultRoute(b []byte) bool {
	for len(b) >= unix.SizeofNlMsghdr+unix.SizeofRtMsg {
		size := int(binary.NativeEndian.Uint32(b))
		if size < unix.SizeofNlMsghdr+unix.SizeofRtMsg || size > len(b) {
			return false
		}
		kind := binary.NativeEndian.Uint16(b[4:])
		rt := b[unix.SizeofNlMsghdr:]
		dstLen, table, route := rt[1], rt[4], rt[7]
		if kind == unix.RTM_NEWROUTE && dstLen == 0 && table == unix.RT_TABLE_MAIN && route == unix.RTN_UNICAST {
			return true
		}
		b = b[min((size+unix.NLMSG_ALIGNTO-1)&^(unix.NLMSG_ALIGNTO-1), len(b)):]
	}
	return false
}
