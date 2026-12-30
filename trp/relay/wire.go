package relay

import (
	"errors"
	"unicode/utf8"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/transport"
	"tuios.dev/trp/wire"
)

// Frame types of trp-relay/1. They are a namespace of their own: a relay
// connection carries no TRP session frames.
const (
	TypeHello      frame.Type = 0x01
	TypeWelcome    frame.Type = 0x02
	TypeTicket     frame.Type = 0x03
	TypeSend       frame.Type = 0x04
	TypeRecv       frame.Type = 0x05
	TypePeerGone   frame.Type = 0x06
	TypePing       frame.Type = 0x07
	TypePong       frame.Type = 0x08
	TypeHealth     frame.Type = 0x09
	TypeRestarting frame.Type = 0x0a
	TypeClose      frame.Type = 0x0b
)

// MaxFrame is the largest frame body on a relay connection. A receiver
// closes the connection on a longer frame, so a relay never buffers large
// frames.
const MaxFrame = 2048

// MaxPacket is the largest packet in a Send or a Recv: the frame limit less
// the node id and the field headers.
const MaxPacket = MaxFrame - 64

const (
	sigLen      = 64
	maxBuild    = 64
	maxText     = 256
	maxPingData = 32
)

// ErrMalformed reports a relay frame body that is not valid protobuf wire
// format for its message, or breaks a limit.
var ErrMalformed = errors.New("trp/relay: malformed frame")

// GoneReason says why the relay cannot reach a peer.
type GoneReason uint32

// Reasons of a PeerGone frame.
const (
	GoneNotHomed      GoneReason = 1
	GoneTicketRefused GoneReason = 2
	GoneLeft          GoneReason = 3
)

func (r GoneReason) String() string {
	switch r {
	case GoneNotHomed:
		return "not homed"
	case GoneTicketRefused:
		return "ticket refused"
	case GoneLeft:
		return "left"
	}
	return "unknown"
}

// Close codes.
const (
	CloseNormal      uint32 = 0
	CloseProtocol    uint32 = 1
	CloseHomeRefused uint32 = 2
	CloseReplaced    uint32 = 3
	CloseIdle        uint32 = 4
	CloseShutdown    uint32 = 5
	CloseBusy        uint32 = 6
)

// Hello is the first frame of a peer (RelayHello).
type Hello struct {
	Node  transport.NodeID
	Sig   [sigLen]byte
	Home  bool
	Build string
	// Lane tells the connections of one node apart. A client picks a random
	// number and keeps it when it connects again. A home sends none.
	Lane uint64
}

// Welcome is the relay's answer to a valid Hello (RelayWelcome). It gives
// the limits the relay applies to the connection.
type Welcome struct {
	MaxPacket      uint64
	BytesPerSecond uint64
	Burst          uint64
	KeepaliveMS    uint64
	// STUNPort is the UDP port of the STUN server on the host of the relay,
	// or zero.
	STUNPort uint64
}

// Packet is the body of a Send (Peer is the destination) and of a Recv (Peer
// is the source). Lane is the lane of the client end: the source in a Recv
// of a home, the destination in its Send.
type Packet struct {
	Peer   transport.NodeID
	Packet []byte
	Lane   uint64
}

// PeerGone tells a peer that the relay cannot reach a node.
type PeerGone struct {
	Node   transport.NodeID
	Reason GoneReason
	Lane   uint64
}

// Restarting tells a peer that the relay stops, and when to come back.
type Restarting struct {
	ReconnectInMS uint64
	TryForMS      uint64
}

// Close ends the connection. The sender closes after it.
type Close struct {
	Code   uint32
	Reason string
}

func appendBytesField(b []byte, num int, v []byte) []byte {
	if len(v) == 0 {
		return b
	}
	return wire.AppendBytes(wire.AppendTag(b, num, wire.BytesType), v)
}

func appendVarintField(b []byte, num int, v uint64) []byte {
	if v == 0 {
		return b
	}
	return wire.AppendVarint(wire.AppendTag(b, num, wire.VarintType), v)
}

func walk(b []byte, fn func(num, typ int, v uint64, bs []byte) error) error {
	for len(b) > 0 {
		num, typ, n := wire.ConsumeTag(b)
		if n < 0 {
			return ErrMalformed
		}
		b = b[n:]
		var v uint64
		var bs []byte
		switch typ {
		case wire.VarintType:
			v, n = wire.ConsumeVarint(b)
		case wire.BytesType:
			bs, n = wire.ConsumeBytes(b)
		default:
			n = wire.SkipField(b, num, typ)
		}
		if n < 0 {
			return ErrMalformed
		}
		b = b[n:]
		if typ != wire.VarintType && typ != wire.BytesType {
			continue
		}
		if err := fn(num, typ, v, bs); err != nil {
			return err
		}
	}
	return nil
}

func wantBytes(typ int, bs []byte, n int) ([]byte, error) {
	if typ != wire.BytesType || len(bs) > n {
		return nil, ErrMalformed
	}
	return bs, nil
}

func wantText(typ int, bs []byte, n int) (string, error) {
	if typ != wire.BytesType || len(bs) > n || !utf8.Valid(bs) {
		return "", ErrMalformed
	}
	return string(bs), nil
}

func wantVarint(typ int, v uint64) (uint64, error) {
	if typ != wire.VarintType {
		return 0, ErrMalformed
	}
	return v, nil
}

func wantUint32(typ int, v uint64) (uint32, error) {
	if typ != wire.VarintType || v > 1<<32-1 {
		return 0, ErrMalformed
	}
	return uint32(v), nil
}

// Append encodes m.
func (m *Hello) Append(b []byte) []byte {
	b = appendBytesField(b, 1, m.Node[:])
	b = appendBytesField(b, 2, m.Sig[:])
	b = appendVarintField(b, 3, wire.Bool(m.Home))
	b = appendBytesField(b, 4, []byte(m.Build))
	return appendVarintField(b, 5, m.Lane)
}

// Decode reads m. The node id and the signature must be there, at their
// exact lengths.
func (m *Hello) Decode(b []byte) error {
	*m = Hello{}
	var node, sig bool
	err := walk(b, func(num, typ int, v uint64, bs []byte) error {
		switch num {
		case 1:
			if typ != wire.BytesType || len(bs) != len(m.Node) {
				return ErrMalformed
			}
			copy(m.Node[:], bs)
			node = true
		case 2:
			if typ != wire.BytesType || len(bs) != sigLen {
				return ErrMalformed
			}
			copy(m.Sig[:], bs)
			sig = true
		case 3:
			if typ != wire.VarintType {
				return ErrMalformed
			}
			m.Home = v != 0
		case 4:
			s, err := wantText(typ, bs, maxBuild)
			m.Build = s
			return err
		case 5:
			n, err := wantVarint(typ, v)
			m.Lane = n
			return err
		}
		return nil
	})
	if err == nil && (!node || !sig) {
		err = ErrMalformed
	}
	return err
}

// Append encodes m.
func (m *Welcome) Append(b []byte) []byte {
	b = appendVarintField(b, 1, m.MaxPacket)
	b = appendVarintField(b, 2, m.BytesPerSecond)
	b = appendVarintField(b, 3, m.Burst)
	b = appendVarintField(b, 4, m.KeepaliveMS)
	return appendVarintField(b, 5, m.STUNPort)
}

// Decode reads m.
func (m *Welcome) Decode(b []byte) error {
	*m = Welcome{}
	return walk(b, func(num, typ int, v uint64, _ []byte) (err error) {
		switch num {
		case 1:
			m.MaxPacket, err = wantVarint(typ, v)
		case 2:
			m.BytesPerSecond, err = wantVarint(typ, v)
		case 3:
			m.Burst, err = wantVarint(typ, v)
		case 4:
			m.KeepaliveMS, err = wantVarint(typ, v)
		case 5:
			if m.STUNPort, err = wantVarint(typ, v); m.STUNPort > 65535 {
				err = ErrMalformed
			}
		}
		return err
	})
}

func appendTicket(b, ticket []byte) []byte { return appendBytesField(b, 1, ticket) }

func decodeTicketFrame(b []byte) ([]byte, error) {
	var t []byte
	err := walk(b, func(num, typ int, _ uint64, bs []byte) (err error) {
		if num == 1 {
			t, err = wantBytes(typ, bs, TicketLen)
		}
		return err
	})
	if err == nil && len(t) != TicketLen {
		err = ErrMalformed
	}
	return t, err
}

// Append encodes m.
func (m *Packet) Append(b []byte) []byte {
	b = appendBytesField(b, 1, m.Peer[:])
	b = appendBytesField(b, 2, m.Packet)
	return appendVarintField(b, 3, m.Lane)
}

func (m *Packet) size() int {
	n := wire.SizeTag(1) + wire.SizeBytes(len(m.Peer))
	if len(m.Packet) > 0 {
		n += wire.SizeTag(2) + wire.SizeBytes(len(m.Packet))
	}
	if m.Lane != 0 {
		n += wire.SizeTag(3) + wire.SizeVarint(m.Lane)
	}
	return n
}

// Decode reads m. Packet aliases b. The peer must be there.
func (m *Packet) Decode(b []byte) error {
	*m = Packet{}
	var peer bool
	err := walk(b, func(num, typ int, v uint64, bs []byte) (err error) {
		switch num {
		case 1:
			if typ != wire.BytesType || len(bs) != len(m.Peer) {
				return ErrMalformed
			}
			copy(m.Peer[:], bs)
			peer = true
		case 2:
			m.Packet, err = wantBytes(typ, bs, MaxPacket)
		case 3:
			m.Lane, err = wantVarint(typ, v)
		}
		return err
	})
	if err == nil && !peer {
		err = ErrMalformed
	}
	return err
}

// Append encodes m.
func (m *PeerGone) Append(b []byte) []byte {
	b = appendBytesField(b, 1, m.Node[:])
	b = appendVarintField(b, 2, uint64(m.Reason))
	return appendVarintField(b, 3, m.Lane)
}

// Decode reads m.
func (m *PeerGone) Decode(b []byte) error {
	*m = PeerGone{}
	var node bool
	err := walk(b, func(num, typ int, v uint64, bs []byte) error {
		switch num {
		case 1:
			if typ != wire.BytesType || len(bs) != len(m.Node) {
				return ErrMalformed
			}
			copy(m.Node[:], bs)
			node = true
		case 2:
			r, err := wantUint32(typ, v)
			m.Reason = GoneReason(r)
			return err
		case 3:
			n, err := wantVarint(typ, v)
			m.Lane = n
			return err
		}
		return nil
	})
	if err == nil && !node {
		err = ErrMalformed
	}
	return err
}

func appendPing(b, data []byte) []byte { return appendBytesField(b, 1, data) }

func decodePing(b []byte) ([]byte, error) {
	var data []byte
	err := walk(b, func(num, typ int, _ uint64, bs []byte) (err error) {
		if num == 1 {
			data, err = wantBytes(typ, bs, maxPingData)
		}
		return err
	})
	return data, err
}

func appendHealth(b []byte, text string) []byte { return appendBytesField(b, 1, []byte(text)) }

func decodeHealth(b []byte) (string, error) {
	var s string
	err := walk(b, func(num, typ int, _ uint64, bs []byte) (err error) {
		if num == 1 {
			s, err = wantText(typ, bs, maxText)
		}
		return err
	})
	return s, err
}

// Append encodes m.
func (m *Restarting) Append(b []byte) []byte {
	b = appendVarintField(b, 1, m.ReconnectInMS)
	return appendVarintField(b, 2, m.TryForMS)
}

// Decode reads m.
func (m *Restarting) Decode(b []byte) error {
	*m = Restarting{}
	return walk(b, func(num, typ int, v uint64, _ []byte) (err error) {
		switch num {
		case 1:
			m.ReconnectInMS, err = wantVarint(typ, v)
		case 2:
			m.TryForMS, err = wantVarint(typ, v)
		}
		return err
	})
}

// Append encodes m.
func (m *Close) Append(b []byte) []byte {
	b = appendVarintField(b, 1, uint64(m.Code))
	return appendBytesField(b, 2, []byte(m.Reason))
}

// Decode reads m.
func (m *Close) Decode(b []byte) error {
	*m = Close{}
	return walk(b, func(num, typ int, v uint64, bs []byte) (err error) {
		switch num {
		case 1:
			m.Code, err = wantUint32(typ, v)
		case 2:
			m.Reason, err = wantText(typ, bs, maxText)
		}
		return err
	})
}

func encodeFrame(t frame.Type, body []byte) []byte {
	b, _ := frame.Append(make([]byte, 0, frame.HeaderLen(t, len(body))+len(body)), t, body)
	return b
}
