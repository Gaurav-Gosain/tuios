package netwatch

import (
	"encoding/binary"
	"testing"

	"golang.org/x/sys/unix"
)

func routeMessage(kind uint16, dstLen, table, route byte) []byte {
	b := make([]byte, unix.SizeofNlMsghdr+unix.SizeofRtMsg+8)
	binary.NativeEndian.PutUint32(b, uint32(len(b)))
	binary.NativeEndian.PutUint16(b[4:], kind)
	rt := b[unix.SizeofNlMsghdr:]
	rt[1], rt[4], rt[7] = dstLen, table, route
	return b
}

// TestOnlyANewDefaultRouteCounts: containers and VPNs change many routes, and
// none of those says that this machine is on a network again.
func TestOnlyANewDefaultRouteCounts(t *testing.T) {
	def := routeMessage(unix.RTM_NEWROUTE, 0, unix.RT_TABLE_MAIN, unix.RTN_UNICAST)
	subnet := routeMessage(unix.RTM_NEWROUTE, 24, unix.RT_TABLE_MAIN, unix.RTN_UNICAST)
	for name, c := range map[string]struct {
		b    []byte
		want bool
	}{
		"default":              {def, true},
		"after another":        {append(append([]byte{}, subnet...), def...), true},
		"subnet":               {subnet, false},
		"removed":              {routeMessage(unix.RTM_DELROUTE, 0, unix.RT_TABLE_MAIN, unix.RTN_UNICAST), false},
		"another table":        {routeMessage(unix.RTM_NEWROUTE, 0, 52, unix.RTN_UNICAST), false},
		"unreachable":          {routeMessage(unix.RTM_NEWROUTE, 0, unix.RT_TABLE_MAIN, unix.RTN_UNREACHABLE), false},
		"cut short":            {def[:20], false},
		"a size of zero":       {make([]byte, 64), false},
		"larger than the data": {append([]byte{255, 255, 0, 0}, def[4:]...), false},
	} {
		if got := addsDefaultRoute(c.b); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
