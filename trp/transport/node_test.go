package transport

import (
	"crypto/ed25519"
	"crypto/x509"
	"encoding/hex"
	"testing"
)

// TestNodePinIsTheTLSPin is a security boundary test: the pin a client
// derives from a node id must be the pin TLS checks, which is the SHA-256 of
// the DER SubjectPublicKeyInfo of the server key. The known answer is the
// public key of RFC 8032 section 7.1, test 1.
func TestNodePinIsTheTLSPin(t *testing.T) {
	pub, _ := hex.DecodeString("d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a")
	n, err := NodeIDFromBytes(pub)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := n.String(), "25njqamcweflpvkl73j4szahhihoc4xt3ktcgjnpaingr5yhkena"; got != want {
		t.Fatalf("text form %s, want %s", got, want)
	}
	spki, err := x509.MarshalPKIXPublicKey(ed25519.PublicKey(pub))
	if err != nil {
		t.Fatal(err)
	}
	if n.Pin() != PinOf(spki) {
		t.Fatalf("node pin %s, TLS pin %s", n.Pin(), PinOf(spki))
	}
	id, err := GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	if id.Node().Pin() != id.Pin() {
		t.Fatalf("identity node pin %s, identity pin %s", id.Node().Pin(), id.Pin())
	}
}

func FuzzParseNodeID(f *testing.F) {
	f.Add("25njqamcweflpvkl73j4szahhihoc4xt3ktcgjnpaingr5yhkena")
	f.Add("25njqamcweflpvkl73j4szahhihoc4xt3ktcgjnpaingr5yhkenb")
	f.Add("25NJQAMCWEFLPVKL73J4SZAHHIHOC4XT3KTCGJNPAINGR5YHKENA")
	f.Add("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	f.Add("")
	f.Fuzz(func(t *testing.T, s string) {
		n, err := ParseNodeID(s)
		if err != nil {
			if !n.IsZero() {
				t.Fatalf("%q: an error with node %x", s, n)
			}
			return
		}
		if n.String() != s {
			t.Fatalf("%q parses to %x, which prints as %q", s, n, n.String())
		}
		back, err := ParseNodeID(n.String())
		if err != nil || back != n {
			t.Fatalf("%x does not round trip: %v", n, err)
		}
	})
}
