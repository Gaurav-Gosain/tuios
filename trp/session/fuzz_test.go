package session

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"reflect"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"tuios.dev/trp/frame"
)

func FuzzVerifyProof(f *testing.F) {
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	s, _ := ssh.NewSignerFromKey(priv)
	msg := []byte("exporter value")
	sig, _ := SignProof(s, msg)
	f.Add(sig, msg)
	f.Add([]byte("SSHSIG\x00\x00\x00\x01"), msg)
	f.Fuzz(func(t *testing.T, blob, m []byte) {
		key, err := VerifyProof(blob, m)
		if err == nil && key == nil {
			t.Fatal("verified with no key")
		}
		if err == nil && !bytes.Equal(m, msg) {
			t.Fatal("a proof verified for another message")
		}
	})
}

func FuzzAuthorizedKeys(f *testing.F) {
	f.Add([]byte("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIBk0d5u2dH9H7vYkO8a9lYkM2W2YlYhZr1kS3sYH1e8U a@b\n"))
	f.Add([]byte("command=\"x\" ssh-ed25519 AAAA a\ncert-authority ssh-rsa AAAA\n#c\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		_ = parseAuthorizedKeys(data, false)
		_ = parseAuthorizedKeys(data, true)
	})
}

func FuzzTokenCheck(f *testing.F) {
	k := NewTokenKey()
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	s, _ := ssh.NewSignerFromKey(priv)
	good := k.Mint(NewSessionID(), s.PublicKey(), time.Now().Add(time.Hour))
	f.Add(good)
	f.Add([]byte{1, 2, 3})
	f.Fuzz(func(t *testing.T, tok []byte) {
		got, err := k.Check(tok, time.Now())
		if err == nil && !bytes.Equal(tok, good) {
			t.Fatalf("a token that was never minted passed: %x", tok)
		}
		if err == nil && !got.BoundTo(s.PublicKey()) {
			t.Fatal("the minted token lost its key")
		}
	})
}

type message interface {
	Append([]byte) []byte
	Decode([]byte) error
}

func FuzzDecodeMessages(f *testing.F) {
	h := Hello{Version: 1, Caps: 3, ResumeToken: []byte("t"), Panes: []PaneSeq{{"p1", 9}}, Build: "dev"}
	f.Add(h.Append(nil))
	so := StreamOpen{Family: 3, Pane: "abc", Transfer: 7}
	f.Add(so.Append(nil))
	w := Welcome{SessionID: make([]byte, 16), ResumeToken: []byte("x"), Resumed: true}
	f.Add(w.Append(nil))
	f.Fuzz(func(t *testing.T, b []byte) {
		for _, mk := range []func() message{
			func() message { return new(StreamOpen) },
			func() message { return new(Hello) },
			func() message { return new(Auth) },
			func() message { return new(AuthResult) },
			func() message { return new(Welcome) },
			func() message { return new(ErrorMsg) },
			func() message { return new(Verb) },
			func() message { return new(VerbResult) },
			func() message { return new(Ping) },
			func() message { return new(PaneOutputHeader) },
			func() message { return new(Input) },
			func() message { return new(InputAck) },
		} {
			m := mk()
			if m.Decode(b) != nil {
				continue
			}
			again := mk()
			if err := again.Decode(m.Append(nil)); err != nil {
				t.Fatalf("%T: re-decode of its own encoding: %v", m, err)
			}
			if !reflect.DeepEqual(normal(m), normal(again)) {
				t.Fatalf("%T: round trip changed the message: %+v vs %+v", m, m, again)
			}
		}
	})
}

func normal(m message) message {
	switch v := m.(type) {
	case *Hello:
		c := *v
		if len(c.ResumeToken) == 0 {
			c.ResumeToken = nil
		}
		if len(c.Panes) == 0 {
			c.Panes = nil
		}
		return &c
	case *Auth:
		c := *v
		if len(c.Sig) == 0 {
			c.Sig = nil
		}
		return &c
	case *Welcome:
		c := *v
		if len(c.SessionID) == 0 {
			c.SessionID = nil
		}
		if len(c.ResumeToken) == 0 {
			c.ResumeToken = nil
		}
		return &c
	case *Verb:
		c := *v
		if len(c.Params) == 0 {
			c.Params = nil
		}
		return &c
	case *VerbResult:
		c := *v
		if len(c.Result) == 0 {
			c.Result = nil
		}
		return &c
	case *Input:
		c := *v
		if len(c.Data) == 0 {
			c.Data = nil
		}
		return &c
	}
	return m
}

func FuzzReadOpen(f *testing.F) {
	ok, _ := frame.Append(nil, frame.TypeStreamOpen, (&StreamOpen{Family: 3, Pane: "p"}).Append(nil))
	f.Add(ok)
	f.Add([]byte{0x01, 0x80, 0x00})
	link, _ := frame.Append(nil, frame.TypeStreamOpen, (&StreamOpen{Family: 11, Link: []byte(`{"from":"hub"}`)}).Append(nil))
	f.Add(link)
	f.Fuzz(func(t *testing.T, b []byte) {
		open, err := readOpen(bytes.NewReader(b))
		if err != nil {
			return
		}
		again, err := readOpen(bytes.NewReader(mustAppendOpen(t, open)))
		if err != nil || again.Family != open.Family || again.Pane != open.Pane || again.Transfer != open.Transfer || !bytes.Equal(again.Link, open.Link) {
			t.Fatalf("round trip: %+v became %+v (%v)", open, again, err)
		}
	})
}

func mustAppendOpen(t *testing.T, o StreamOpen) []byte {
	b, err := frame.Append(nil, frame.TypeStreamOpen, o.Append(nil))
	if err != nil {
		t.Fatal(err)
	}
	return b
}
