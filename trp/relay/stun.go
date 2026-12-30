package relay

import (
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"time"
)

const (
	stunHeader   = 20
	stunMagic    = 0x2112a442
	stunRequest  = 0x0001
	stunSuccess  = 0x0101
	stunXorAddr  = 0x0020
	stunSoftware = 0x8022
	stunMinimum  = 44
)

// STUNRequest is a STUN binding request (RFC 8489) with the transaction id
// txid. It is as long as the longest answer, so a STUN server that takes only
// such requests cannot make a flood larger.
func STUNRequest(txid [12]byte) []byte {
	b := make([]byte, stunMinimum)
	binary.BigEndian.PutUint16(b[0:], stunRequest)
	binary.BigEndian.PutUint16(b[2:], stunMinimum-stunHeader)
	binary.BigEndian.PutUint32(b[4:], stunMagic)
	copy(b[8:], txid[:])
	binary.BigEndian.PutUint16(b[20:], stunSoftware)
	binary.BigEndian.PutUint16(b[22:], 20)
	copy(b[24:], "tuios               ")
	return b
}

// IsSTUN reports whether b looks like a STUN message.
func IsSTUN(b []byte) bool {
	return len(b) >= stunHeader && b[0] < 0x40 && binary.BigEndian.Uint32(b[4:]) == stunMagic
}

// ParseSTUNAnswer reads the transaction id and the address in a STUN binding
// answer.
func ParseSTUNAnswer(b []byte) (txid [12]byte, addr netip.AddrPort, ok bool) {
	if !IsSTUN(b) || binary.BigEndian.Uint16(b) != stunSuccess {
		return txid, addr, false
	}
	copy(txid[:], b[8:20])
	n := int(binary.BigEndian.Uint16(b[2:]))
	rest := b[stunHeader:]
	if n > len(rest) {
		return txid, addr, false
	}
	rest = rest[:n]
	for len(rest) >= 4 {
		typ, size := binary.BigEndian.Uint16(rest), int(binary.BigEndian.Uint16(rest[2:]))
		rest = rest[4:]
		if size > len(rest) {
			return txid, addr, false
		}
		if typ == stunXorAddr {
			addr, ok = xorAddr(rest[:size], b[4:20])
			return txid, addr, ok
		}
		rest = rest[min((size+3)&^3, len(rest)):]
	}
	return txid, addr, false
}

func xorAddr(v, mask []byte) (netip.AddrPort, bool) {
	size := len(v) - 4
	if size != 4 && size != 16 || v[1] != 1 && v[1] != 2 || (v[1] == 1) != (size == 4) {
		return netip.AddrPort{}, false
	}
	port := binary.BigEndian.Uint16(v[2:]) ^ stunMagic>>16
	ip := make([]byte, size)
	for i := range ip {
		ip[i] = v[4+i] ^ mask[i]
	}
	a, ok := netip.AddrFromSlice(ip)
	return netip.AddrPortFrom(a.Unmap(), port), ok && port != 0
}

func stunAnswer(req []byte, from netip.AddrPort) []byte {
	ip := from.Addr().Unmap().AsSlice()
	b := make([]byte, stunHeader+8+len(ip))
	binary.BigEndian.PutUint16(b[0:], stunSuccess)
	binary.BigEndian.PutUint16(b[2:], uint16(8+len(ip)))
	copy(b[4:20], req[4:20])
	binary.BigEndian.PutUint16(b[20:], stunXorAddr)
	binary.BigEndian.PutUint16(b[22:], uint16(4+len(ip)))
	b[25] = 1
	if len(ip) == 16 {
		b[25] = 2
	}
	binary.BigEndian.PutUint16(b[26:], from.Port()^stunMagic>>16)
	for i := range ip {
		b[28+i] = ip[i] ^ b[4+i]
	}
	return b
}

const stunPerSecond = 500

// ServeSTUN answers STUN binding requests on pc until pc closes. It answers
// only a request that is at least as long as the answer, and at most 500 in a
// second.
func ServeSTUN(pc *net.UDPConn) error {
	buf := make([]byte, 1500)
	left := newBucket(stunPerSecond, stunPerSecond, time.Now())
	for {
		n, from, err := pc.ReadFromUDPAddrPort(buf)
		if errors.Is(err, net.ErrClosed) {
			return nil
		}
		if err != nil {
			continue
		}
		req := buf[:n]
		if n < stunMinimum || !IsSTUN(req) || binary.BigEndian.Uint16(req) != stunRequest || !left.take(1, time.Now()) {
			continue
		}
		_, _ = pc.WriteToUDPAddrPort(stunAnswer(req, from), from)
	}
}
