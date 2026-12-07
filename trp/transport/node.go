package transport

import (
	"crypto/ed25519"
	"encoding/base32"
	"errors"
	"strings"
)

// NodeID is a peer's 32-byte Ed25519 public key. The node id of a server is
// its TRP server key, so a node id carries the server's pin: Pin derives it.
// A client that holds only a pin learns the node id from Welcome.node, after
// it checks that the node id gives that pin.
type NodeID [ed25519.PublicKeySize]byte

// NodeIDLen is the length of the text form of a node id: unpadded base32 of
// 32 bytes. It fits a DNS label, so a node id can stand in the host part of
// a tuios:// URI.
const NodeIDLen = 52

var nodeEncoding = base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)

// ed25519SPKIPrefix is the DER SubjectPublicKeyInfo of an Ed25519 key, less
// the 32 key bytes that follow it (RFC 8410).
var ed25519SPKIPrefix = [...]byte{0x30, 0x2a, 0x30, 0x05, 0x06, 0x03, 0x2b, 0x65, 0x70, 0x03, 0x21, 0x00}

// ErrBadNodeID reports text that is not a node id.
var ErrBadNodeID = errors.New("trp: a node id is 52 characters of lowercase base32")

// String renders the node id as lowercase unpadded base32.
func (n NodeID) String() string { return nodeEncoding.EncodeToString(n[:]) }

// IsZero reports an unset node id.
func (n NodeID) IsZero() bool { return n == NodeID{} }

// Pin is the pin of the key n names.
func (n NodeID) Pin() Pin {
	spki := make([]byte, 0, len(ed25519SPKIPrefix)+len(n))
	spki = append(append(spki, ed25519SPKIPrefix[:]...), n[:]...)
	return PinOf(spki)
}

// ParseNodeID reads the String form of a node id. It takes only the
// canonical form: 52 lowercase characters whose last one carries no stray
// bits, so each node id has one text form.
func ParseNodeID(s string) (NodeID, error) {
	var n NodeID
	if len(s) != NodeIDLen || strings.ToLower(s) != s {
		return n, ErrBadNodeID
	}
	k, err := nodeEncoding.Decode(n[:], []byte(s))
	if err != nil || k != len(n) || n.String() != s {
		return NodeID{}, ErrBadNodeID
	}
	return n, nil
}

// NodeIDFromBytes reads a node id from its 32 wire bytes.
func NodeIDFromBytes(b []byte) (NodeID, error) {
	var n NodeID
	if len(b) != len(n) {
		return n, ErrBadNodeID
	}
	copy(n[:], b)
	return n, nil
}

// Node is the node id of this identity: its public key.
func (id *Identity) Node() NodeID {
	var n NodeID
	copy(n[:], id.Key.Public().(ed25519.PublicKey))
	return n
}
