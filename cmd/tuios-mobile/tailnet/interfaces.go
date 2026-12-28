package tailnet

import (
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"

	"tailscale.com/net/netmon"
)

// UseInterfaces makes list the source of the device's network interfaces.
// Android refuses the list to native code, so its app must call this before
// the first Start. list gives one line for each interface:
//
//	NAME INDEX MTU UP BROADCAST LOOPBACK POINTTOPOINT MULTICAST | ADDR/BITS ...
//
// The flags are "true" or "false". A line that does not parse is left out.
func UseInterfaces(list func() (string, error)) {
	netmon.RegisterInterfaceGetter(func() ([]netmon.Interface, error) {
		text, err := list()
		if err != nil {
			return nil, err
		}
		return parseInterfaces(text), nil
	})
}

func parseInterfaces(text string) []netmon.Interface {
	var out []netmon.Interface
	for line := range strings.Lines(text) {
		if i, err := parseInterface(strings.TrimSpace(line)); err == nil {
			out = append(out, i)
		}
	}
	return out
}

func parseInterface(line string) (netmon.Interface, error) {
	head, addrs, _ := strings.Cut(line, "|")
	f := strings.Fields(head)
	if len(f) != 8 {
		return netmon.Interface{}, fmt.Errorf("%d fields, not 8", len(f))
	}
	index, err := strconv.Atoi(f[1])
	if err != nil {
		return netmon.Interface{}, err
	}
	mtu, err := strconv.Atoi(f[2])
	if err != nil {
		return netmon.Interface{}, err
	}
	var flags net.Flags
	for i, bit := range []net.Flags{net.FlagUp | net.FlagRunning, net.FlagBroadcast, net.FlagLoopback, net.FlagPointToPoint, net.FlagMulticast} {
		on, err := strconv.ParseBool(f[3+i])
		if err != nil {
			return netmon.Interface{}, err
		}
		if on {
			flags |= bit
		}
	}
	known := []net.Addr{}
	for a := range strings.FieldsSeq(addrs) {
		host, bits, _ := strings.Cut(a, "/")
		host, _, _ = strings.Cut(host, "%")
		ip, err := netip.ParseAddr(host)
		if err != nil {
			continue
		}
		n, err := strconv.Atoi(bits)
		if err != nil || n < 0 || n > ip.BitLen() {
			continue
		}
		known = append(known, &net.IPNet{IP: ip.AsSlice(), Mask: net.CIDRMask(n, ip.BitLen())})
	}
	return netmon.Interface{Interface: &net.Interface{Index: index, MTU: mtu, Name: f[0], Flags: flags}, AltAddrs: known}, nil
}
