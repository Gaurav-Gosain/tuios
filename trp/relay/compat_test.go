package relay

import (
	"bytes"
	"math/rand/v2"
	"testing"

	"google.golang.org/protobuf/proto"

	"tuios.dev/trp/internal/pb/relaypb"
	"tuios.dev/trp/transport"
)

// TestRelayCodecMatchesProtobuf checks the codec of this package against the
// official protobuf runtime on proto/relay.proto, both ways, on random
// values. A peer in another language decodes the bodies with protobuf.
func TestRelayCodecMatchesProtobuf(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	fill := func(b []byte) {
		for i := range b {
			b[i] = byte(r.Uint32())
		}
	}
	data := func(n int) []byte {
		b := make([]byte, r.IntN(n+1))
		fill(b)
		return b
	}
	u := func() uint64 {
		if r.IntN(3) == 0 {
			return 0
		}
		return r.Uint64() >> r.IntN(64)
	}
	node := func() transport.NodeID {
		var n transport.NodeID
		fill(n[:])
		return n
	}
	check := func(name string, ours []byte, ref proto.Message, back func([]byte) error) {
		t.Helper()
		want, err := proto.MarshalOptions{Deterministic: true}.Marshal(ref)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(ours, want) {
			t.Fatalf("%s: ours % x, protobuf % x", name, ours, want)
		}
		if err := back(want); err != nil {
			t.Fatalf("%s: decode the protobuf bytes: %v", name, err)
		}
	}
	for range 500 {
		h := Hello{Node: node(), Home: r.IntN(2) == 0, Build: string(bytes.ToValidUTF8(data(maxBuild), nil)), Lane: u()}
		fill(h.Sig[:])
		var h2 Hello
		check("Hello", h.Append(nil), &relaypb.RelayHello{Node: h.Node[:], Sig: h.Sig[:], Home: h.Home, Build: h.Build, Lane: h.Lane}, func(b []byte) error {
			if err := h2.Decode(b); err != nil || h2 != h {
				t.Fatalf("Hello decode: %v %+v", err, h2)
			}
			return nil
		})

		w := Welcome{MaxPacket: u(), BytesPerSecond: u(), Burst: u(), KeepaliveMS: u(), STUNPort: uint64(r.IntN(65536))}
		var w2 Welcome
		check("Welcome", w.Append(nil), &relaypb.RelayWelcome{MaxPacket: w.MaxPacket, BytesPerSecond: w.BytesPerSecond, Burst: w.Burst, KeepaliveMs: w.KeepaliveMS, StunPort: w.STUNPort}, func(b []byte) error {
			if err := w2.Decode(b); err != nil || w2 != w {
				t.Fatalf("Welcome decode: %v", err)
			}
			return nil
		})

		p := Packet{Peer: node(), Packet: data(MaxPacket), Lane: u()}
		var p2 Packet
		check("Packet", p.Append(nil), &relaypb.Packet{Peer: p.Peer[:], Packet: p.Packet, Lane: p.Lane}, func(b []byte) error {
			if err := p2.Decode(b); err != nil || p2.Peer != p.Peer || p2.Lane != p.Lane || !bytes.Equal(p2.Packet, p.Packet) {
				t.Fatalf("Packet decode: %v", err)
			}
			return nil
		})

		g := PeerGone{Node: node(), Reason: GoneReason(r.IntN(4)), Lane: u()}
		var g2 PeerGone
		check("PeerGone", g.Append(nil), &relaypb.PeerGone{Node: g.Node[:], Reason: relaypb.GoneReason(g.Reason), Lane: g.Lane}, func(b []byte) error {
			if err := g2.Decode(b); err != nil || g2 != g {
				t.Fatalf("PeerGone decode: %v", err)
			}
			return nil
		})

		tk := make([]byte, TicketLen)
		fill(tk)
		check("Ticket", appendTicket(nil, tk), &relaypb.Ticket{Ticket: tk}, func(b []byte) error {
			if got, err := decodeTicketFrame(b); err != nil || !bytes.Equal(got, tk) {
				t.Fatalf("Ticket decode: %v", err)
			}
			return nil
		})

		pd := data(maxPingData)
		check("Ping", appendPing(nil, pd), &relaypb.Ping{Data: pd}, func(b []byte) error {
			if got, err := decodePing(b); err != nil || !bytes.Equal(got, pd) {
				t.Fatalf("Ping decode: %v", err)
			}
			return nil
		})

		text := string(bytes.ToValidUTF8(data(maxText), nil))
		check("Health", appendHealth(nil, text), &relaypb.Health{Text: text}, func(b []byte) error {
			if got, err := decodeHealth(b); err != nil || got != text {
				t.Fatalf("Health decode: %v", err)
			}
			return nil
		})

		rs := Restarting{ReconnectInMS: u(), TryForMS: u()}
		var rs2 Restarting
		check("Restarting", rs.Append(nil), &relaypb.Restarting{ReconnectInMs: rs.ReconnectInMS, TryForMs: rs.TryForMS}, func(b []byte) error {
			if err := rs2.Decode(b); err != nil || rs2 != rs {
				t.Fatalf("Restarting decode: %v", err)
			}
			return nil
		})

		cl := Close{Code: uint32(r.IntN(7)), Reason: text}
		var cl2 Close
		check("Close", cl.Append(nil), &relaypb.Close{Code: relaypb.CloseCode(cl.Code), Reason: cl.Reason}, func(b []byte) error {
			if err := cl2.Decode(b); err != nil || cl2 != cl {
				t.Fatalf("Close decode: %v", err)
			}
			return nil
		})
	}
}
