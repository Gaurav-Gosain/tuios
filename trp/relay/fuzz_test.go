package relay

import (
	"bufio"
	"bytes"
	"crypto/ed25519"
	"io"
	"net"
	"testing"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/transport"
)

func fuzzSeeds(f *testing.F) {
	var node transport.NodeID
	node[0] = 1
	for _, s := range [][]byte{
		nil,
		encodeFrame(TypeSend, (&Packet{Peer: node, Packet: []byte("x")}).Append(nil)),
		encodeFrame(TypeTicket, appendTicket(nil, make([]byte, TicketLen))),
		encodeFrame(TypePing, appendPing(nil, []byte("12345678"))),
		encodeFrame(TypeClose, (&Close{Code: 1, Reason: "r"}).Append(nil)),
		encodeFrame(TypeHello, nil),
		{0x04, 0x81, 0x80, 0x00},
		{0x04, 0xff, 0x7f},
		{0x7f, 0x02, 0x08, 0x01},
	} {
		f.Add(s)
	}
}

// FuzzRelayFrames reads relay frames as both ends do and decodes each body.
// It checks that the reader never returns a body over MaxFrame, that no
// decoder panics, and that a body that decodes encodes back to a body that
// decodes to the same value.
func FuzzRelayFrames(f *testing.F) {
	fuzzSeeds(f)
	f.Fuzz(func(t *testing.T, in []byte) {
		r := frame.NewReader(bytes.NewReader(in))
		r.SetMaxSize(MaxFrame)
		for {
			fr, err := r.Next()
			if err != nil {
				return
			}
			if len(fr.Body) > MaxFrame {
				t.Fatalf("body of %d bytes over the limit", len(fr.Body))
			}
			roundTrip(t, fr)
		}
	})
}

func roundTrip(t *testing.T, fr frame.Frame) {
	switch fr.Type {
	case TypeHello:
		var a, b Hello
		if a.Decode(fr.Body) == nil {
			if err := b.Decode(a.Append(nil)); err != nil || a != b {
				t.Fatalf("Hello round trip: %v %+v %+v", err, a, b)
			}
		}
	case TypeWelcome:
		var a, b Welcome
		if a.Decode(fr.Body) == nil {
			if err := b.Decode(a.Append(nil)); err != nil || a != b {
				t.Fatalf("Welcome round trip: %v", err)
			}
		}
	case TypeSend, TypeRecv:
		var a, b Packet
		if a.Decode(fr.Body) == nil {
			if len(a.Packet) > MaxPacket {
				t.Fatalf("packet of %d bytes over the limit", len(a.Packet))
			}
			if err := b.Decode(a.Append(nil)); err != nil || a.Peer != b.Peer || a.Lane != b.Lane || !bytes.Equal(a.Packet, b.Packet) {
				t.Fatalf("Packet round trip: %v", err)
			}
		}
	case TypePeerGone:
		var a, b PeerGone
		if a.Decode(fr.Body) == nil {
			if err := b.Decode(a.Append(nil)); err != nil || a != b {
				t.Fatalf("PeerGone round trip: %v", err)
			}
		}
	case TypeTicket:
		if tk, err := decodeTicketFrame(fr.Body); err == nil {
			if len(tk) != TicketLen {
				t.Fatalf("ticket of %d bytes", len(tk))
			}
			if p, err := ParseTicket(tk); err == nil {
				_ = p.Verify(p.Subject, p.Expiry.Add(-1))
			}
		}
	case TypePing, TypePong:
		if d, err := decodePing(fr.Body); err == nil && len(d) > maxPingData {
			t.Fatalf("ping data of %d bytes", len(d))
		}
	case TypeHealth:
		_, _ = decodeHealth(fr.Body)
	case TypeRestarting:
		var a, b Restarting
		if a.Decode(fr.Body) == nil {
			if err := b.Decode(a.Append(nil)); err != nil || a != b {
				t.Fatalf("Restarting round trip: %v", err)
			}
		}
	case TypeClose:
		var a, b Close
		if a.Decode(fr.Body) == nil {
			if err := b.Decode(a.Append(nil)); err != nil || a != b {
				t.Fatalf("Close round trip: %v", err)
			}
		}
	}
}

// FuzzRelayServerConn feeds arbitrary frames to the read loop of a relay
// connection that has proved its key and homed. The server must not panic
// and must end the connection when the input ends.
func FuzzRelayServerConn(f *testing.F) {
	fuzzSeeds(f)
	key := ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize))
	s, err := NewServer(Config{URL: "https://relay.test/tuios/relay", Limits: Limits{DialsPerMinute: 1 << 30}, Allow: func(transport.NodeID) bool { return true }})
	if err != nil {
		f.Fatal(err)
	}
	binding := make([]byte, BindingLen)
	h := Hello{Node: NodeOf(key), Home: true}
	h.Sig = SignProof(key, s.URL(), binding)
	hello := encodeFrame(TypeHello, h.Append(nil))
	f.Fuzz(func(t *testing.T, in []byte) {
		a, b := net.Pipe()
		go func() { _, _ = io.Copy(io.Discard, b) }()
		go func() {
			_, _ = b.Write(hello)
			_, _ = b.Write(in)
			_ = b.Close()
		}()
		if !s.admit("fuzz") {
			t.Fatal("admit")
		}
		s.serve(a, bufio.NewReader(a), "fuzz", binding)
		s.release("fuzz")
		if st := s.Stats(); st.Conns != 0 {
			t.Fatalf("%d connections left after the input ended", st.Conns)
		}
	})
}
