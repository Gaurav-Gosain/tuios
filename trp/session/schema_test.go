package session

import (
	"bytes"
	"math/rand/v2"
	"testing"

	"tuios.dev/trp/msg"
)

type schemaCase struct {
	name  string
	ours  []byte
	gen   []byte
	check func(b []byte) error
}

func randBytes(r *rand.Rand, max int) []byte {
	b := make([]byte, r.IntN(max+1))
	for i := range b {
		b[i] = byte(r.Uint32())
	}
	return b
}

func randText(r *rand.Rand, max int) string {
	const chars = "abcdef0123456789-:/ é"
	var s []byte
	for range r.IntN(max + 1) {
		s = append(s, chars[r.IntN(len(chars)-2)])
	}
	if r.IntN(4) == 0 {
		s = append(s, "é"...)
	}
	return string(s)
}

func randExact(r *rand.Rand, n int) []byte {
	if r.IntN(2) == 0 {
		return nil
	}
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(r.Uint32())
	}
	return b
}

func randUint(r *rand.Rand) uint64 {
	switch r.IntN(3) {
	case 0:
		return 0
	case 1:
		return uint64(r.IntN(300))
	}
	return r.Uint64()
}

func schemaCases(r *rand.Rand) []schemaCase {
	var cs []schemaCase
	add := func(name string, ours, gen []byte, check func([]byte) error) {
		cs = append(cs, schemaCase{name, ours, gen, check})
	}

	so := StreamOpen{Family: uint32(r.IntN(8)), Pane: randText(r, 8), Transfer: randUint(r)}
	add("StreamOpen", so.Append(nil), (&msg.StreamOpen{Family: msg.Family(so.Family), Pane: so.Pane, Transfer: so.Transfer}).AppendProto(nil), func(b []byte) error {
		var m StreamOpen
		return eq(m.Decode(b), &m, &so)
	})

	h := Hello{Version: randUint(r), Caps: randUint(r), ResumeToken: randBytes(r, 40), Build: randText(r, 12), RelayKey: randExact(r, nodeLen)}
	gh := msg.Hello{Version: h.Version, Caps: h.Caps, ResumeToken: h.ResumeToken, Build: h.Build, RelayKey: h.RelayKey}
	for range r.IntN(4) {
		p := PaneSeq{Pane: randText(r, 8), Seq: randUint(r)}
		h.Panes = append(h.Panes, p)
		gh.Panes = append(gh.Panes, msg.PaneSeq{Pane: p.Pane, Seq: p.Seq})
	}
	add("Hello", h.Append(nil), gh.AppendProto(nil), func(b []byte) error {
		var m Hello
		return eq(m.Decode(b), &m, &h)
	})

	a := Auth{Sig: randBytes(r, 64), Token: randBytes(r, 64)}
	add("Auth", a.Append(nil), (&msg.Auth{Sig: a.Sig, Token: a.Token}).AppendProto(nil), func(b []byte) error {
		var m Auth
		return eq(m.Decode(b), &m, &a)
	})

	ar := AuthResult{OK: r.IntN(2) == 0, Message: randText(r, 20)}
	add("AuthResult", ar.Append(nil), (&msg.AuthResult{Ok: ar.OK, Message: ar.Message}).AppendProto(nil), func(b []byte) error {
		var m AuthResult
		return eq(m.Decode(b), &m, &ar)
	})

	w := Welcome{SessionID: randBytes(r, 16), ResumeToken: randBytes(r, 40), Caps: randUint(r), Resumed: r.IntN(2) == 0, Principal: randText(r, 20), Node: randExact(r, nodeLen), RelayTicket: randExact(r, ticketLen)}
	for range r.IntN(4) {
		w.Scopes = append(w.Scopes, randText(r, 12))
	}
	for range r.IntN(maxRelays + 1) {
		w.Relays = append(w.Relays, randText(r, 40))
	}
	add("Welcome", w.Append(nil), (&msg.Welcome{SessionID: w.SessionID, ResumeToken: w.ResumeToken, Caps: w.Caps, Resumed: w.Resumed, Principal: w.Principal, Scopes: w.Scopes, Node: w.Node, Relays: w.Relays, RelayTicket: w.RelayTicket}).AppendProto(nil), func(b []byte) error {
		var m Welcome
		return eq(m.Decode(b), &m, &w)
	})

	e := ErrorMsg{Code: uint64(r.IntN(5)), Message: randText(r, 20)}
	add("Error", e.Append(nil), (&msg.Error{Code: msg.ErrorCode(e.Code), Message: e.Message}).AppendProto(nil), func(b []byte) error {
		var m ErrorMsg
		return eq(m.Decode(b), &m, &e)
	})

	v := Verb{ID: randUint(r), Name: randText(r, 12), Params: randBytes(r, 40)}
	add("Verb", v.Append(nil), (&msg.Verb{ID: v.ID, Name: v.Name, Params: v.Params}).AppendProto(nil), func(b []byte) error {
		var m Verb
		return eq(m.Decode(b), &m, &v)
	})

	vr := VerbResult{ID: randUint(r), Result: randBytes(r, 40), Error: randText(r, 12)}
	add("VerbResult", vr.Append(nil), (&msg.VerbResult{ID: vr.ID, Result: vr.Result, Error: vr.Error}).AppendProto(nil), func(b []byte) error {
		var m VerbResult
		return eq(m.Decode(b), &m, &vr)
	})

	p := Ping{Seq: randUint(r), Time: randUint(r)}
	add("Ping", p.Append(nil), (&msg.Ping{Seq: p.Seq, Time: p.Time}).AppendProto(nil), func(b []byte) error {
		var m Ping
		return eq(m.Decode(b), &m, &p)
	})
	add("Pong", p.Append(nil), (&msg.Pong{Seq: p.Seq, Time: p.Time}).AppendProto(nil), func(b []byte) error {
		var m Ping
		return eq(m.Decode(b), &m, &p)
	})

	oh := PaneOutputHeader{Pane: randText(r, 8), Seq: randUint(r), Gap: r.IntN(2) == 0}
	add("PaneOutputHeader", oh.Append(nil), (&msg.PaneOutputHeader{Pane: oh.Pane, Seq: oh.Seq, Gap: oh.Gap}).AppendProto(nil), func(b []byte) error {
		var m PaneOutputHeader
		return eq(m.Decode(b), &m, &oh)
	})

	ib := ImageBegin{Image: randUint(r), Hash: randBytes(r, 32), Size: randUint(r), Format: randText(r, 5), Width: uint32(r.IntN(5000)), Height: uint32(r.IntN(5000)), Preview: r.IntN(2) == 0}
	add("ImageBegin", ib.Append(nil), (&msg.ImageBegin{Image: ib.Image, Hash: ib.Hash, Size: ib.Size, Format: ib.Format, Width: ib.Width, Height: ib.Height, Preview: ib.Preview}).AppendProto(nil), func(b []byte) error {
		var m ImageBegin
		return eq(m.Decode(b), &m, &ib)
	})

	ic := ImageChunk{Image: randUint(r), Offset: randUint(r), Data: randBytes(r, 40)}
	add("ImageChunk", ic.Append(nil), (&msg.ImageChunk{Image: ic.Image, Offset: ic.Offset, Data: ic.Data}).AppendProto(nil), func(b []byte) error {
		var m ImageChunk
		return eq(m.Decode(b), &m, &ic)
	})

	ir := ImageRef{Pane: randText(r, 8), Hash: randBytes(r, 32), Seq: randUint(r), ImageID: uint32(r.IntN(1 << 20)), PlacementID: uint32(r.IntN(300)), Cols: uint32(r.IntN(300)), Rows: uint32(r.IntN(300)), Keys: randText(r, 30)}
	add("ImageRef", ir.Append(nil), (&msg.ImageRef{Pane: ir.Pane, Hash: ir.Hash, Seq: ir.Seq, ImageID: ir.ImageID, PlacementID: ir.PlacementID, Cols: ir.Cols, Rows: ir.Rows, Keys: ir.Keys}).AppendProto(nil), func(b []byte) error {
		var m ImageRef
		return eq(m.Decode(b), &m, &ir)
	})

	ih := ImageHave{Hashes: [][]byte{randBytes(r, 32), randBytes(r, 32)}}
	add("ImageHave", ih.Append(nil), (&msg.ImageHave{Hashes: ih.Hashes}).AppendProto(nil), func(b []byte) error {
		var m ImageHave
		return eq(m.Decode(b), &m, &ih)
	})

	fo := ForwardOpen{Port: uint32(r.IntN(65536))}
	add("ForwardOpen", fo.Append(nil), (&msg.ForwardOpen{Port: fo.Port}).AppendProto(nil), func(b []byte) error {
		var m ForwardOpen
		return eq(m.Decode(b), &m, &fo)
	})

	fd := ForwardData{Data: randBytes(r, 40)}
	add("ForwardData", fd.Append(nil), (&msg.ForwardData{Data: fd.Data}).AppendProto(nil), func(b []byte) error {
		var m ForwardData
		return eq(m.Decode(b), &m, &fd)
	})

	in := Input{Seq: randUint(r), Data: randBytes(r, 40)}
	add("Input", in.Append(nil), (&msg.Input{Seq: in.Seq, Data: in.Data}).AppendProto(nil), func(b []byte) error {
		var m Input
		return eq(m.Decode(b), &m, &in)
	})

	ia := InputAck{Seq: randUint(r)}
	add("InputAck", ia.Append(nil), (&msg.InputAck{Seq: ia.Seq}).AppendProto(nil), func(b []byte) error {
		var m InputAck
		return eq(m.Decode(b), &m, &ia)
	})
	return cs
}

type appender interface{ Append([]byte) []byte }

func eq(err error, got, want appender) error {
	if err != nil {
		return err
	}
	if !bytes.Equal(got.Append(nil), want.Append(nil)) {
		return ErrMalformed
	}
	return nil
}

// TestSchemaMatchesWire is a wire compatibility test. The session package
// encodes its messages by hand, and proto/tuios.proto with the generated msg
// codec is the published schema. Both must make the same bytes for the same
// values, and the session decoder must read what msg writes.
func TestSchemaMatchesWire(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	seen := map[string]bool{}
	for range 2000 {
		for _, c := range schemaCases(r) {
			seen[c.name] = true
			if !bytes.Equal(c.ours, c.gen) {
				t.Fatalf("%s: session and schema differ\nsession % x\nschema  % x", c.name, c.ours, c.gen)
			}
			if err := c.check(c.gen); err != nil {
				t.Fatalf("%s: session cannot read the schema bytes % x: %v", c.name, c.gen, err)
			}
		}
	}
	if len(seen) != 19 {
		t.Fatalf("covered %d messages, want 19", len(seen))
	}
}
