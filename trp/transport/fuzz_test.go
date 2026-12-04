package transport

import (
	"bytes"
	"context"
	"encoding/binary"
	"net"
	"testing"
	"time"
)

func FuzzReadMuxFrame(f *testing.F) {
	f.Add(appendMuxFrame(nil, muxData, 1, []byte("hi")))
	f.Add(appendMuxFrame(nil, muxWindow, 0, binary.BigEndian.AppendUint64(nil, 1<<30)))
	f.Add([]byte{9, 0, 0, 0, 1, 0xff, 0xff, 0xff, 0xff})
	f.Fuzz(func(t *testing.T, b []byte) {
		var hdr [muxHeaderSize]byte
		r := bytes.NewReader(b)
		for {
			fr, err := readMuxFrame(r, &hdr, nil)
			if err != nil {
				return
			}
			if len(fr.payload) > muxMaxPayload {
				t.Fatalf("payload of %d bytes passed the limit", len(fr.payload))
			}
			if fr.typ < muxOpen || fr.typ > muxPong {
				t.Fatalf("type %d passed", fr.typ)
			}
		}
	})
}

// FuzzMuxConn feeds a hostile byte stream to a multiplexer as its peer and
// checks it neither panics nor hangs.
func FuzzMuxConn(f *testing.F) {
	var seed []byte
	seed = appendMuxFrame(seed, muxOpen, 2, nil)
	seed = appendMuxFrame(seed, muxData, 2, []byte("hello"))
	seed = appendMuxFrame(seed, muxFin, 2, nil)
	seed = appendMuxFrame(seed, muxDatagram, 0, []byte("d"))
	seed = appendMuxFrame(seed, muxWindow, 1, binary.BigEndian.AppendUint64(nil, 5))
	seed = appendMuxFrame(seed, muxReset, 2, binary.BigEndian.AppendUint64(nil, 1))
	seed = appendMuxFrame(seed, muxClose, 0, append(binary.BigEndian.AppendUint64(nil, 3), "bye"...))
	f.Add(seed)
	f.Add(appendMuxFrame(nil, muxData, 2, make([]byte, 100)))
	f.Fuzz(func(t *testing.T, b []byte) {
		a, peer := net.Pipe()
		m := newMuxConn(a, nil, true)
		go func() {
			buf := make([]byte, 4096)
			for {
				if _, err := peer.Read(buf); err != nil {
					return
				}
			}
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		go func() {
			for {
				st, err := m.AcceptStream(ctx)
				if err != nil {
					return
				}
				go func() {
					buf := make([]byte, 512)
					_ = st.SetReadDeadline(time.Now().Add(time.Second))
					for {
						if _, err := st.Read(buf); err != nil {
							return
						}
					}
				}()
			}
		}()
		_ = peer.SetWriteDeadline(time.Now().Add(time.Second))
		_, _ = peer.Write(b)
		_ = peer.Close()
		select {
		case <-m.Context().Done():
		case <-time.After(2 * time.Second):
			t.Fatal("the mux did not close after its peer did")
		}
	})
}

func FuzzParsePin(f *testing.F) {
	id, _ := GenerateIdentity()
	f.Add(id.Pin().String())
	f.Add("SHA256:")
	f.Fuzz(func(t *testing.T, s string) {
		p, err := ParsePin(s)
		if err != nil {
			return
		}
		if p.String() != s {
			t.Fatalf("round trip: %q became %q", s, p.String())
		}
	})
}

func FuzzParseFailures(f *testing.F) {
	f.Add("example.com:4433 1700000000\nbad line\n")
	f.Fuzz(func(t *testing.T, s string) {
		m := parseFailures(s)
		if len(m) > maxFailureEntries {
			t.Fatalf("%d entries passed the limit", len(m))
		}
	})
}
