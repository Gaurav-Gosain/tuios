package relay

import (
	"crypto/ed25519"
	"errors"
	"net"
	"net/url"
	"strings"

	"tuios.dev/trp/transport"
)

// ExporterLabel is the TLS exporter label of the relay proof.
const ExporterLabel = "EXPORTER-tuios-relay"

// BindingLen is the length of the value a proof binds: the TLS exporter
// value, or the challenge of a relay behind a proxy.
const BindingLen = 32

// DefaultPath is the HTTP path of the relay upgrade.
const DefaultPath = "/tuios/relay"

// UpgradeProto is the value of the Upgrade header.
const UpgradeProto = "tuios-relay/1"

// AuthHeader is the response header with which a relay behind a proxy says
// that it sends a challenge, because it cannot read the TLS exporter.
const AuthHeader = "Tuios-Relay-Auth"

const authContext = "tuios-relay-auth/1"

// ErrBadURL reports a relay URL that is not https, has user info, a query or
// a fragment, or has no host.
var ErrBadURL = errors.New("trp/relay: a relay URL is https://HOST[:PORT]/PATH with no user info, query or fragment")

// NormalizeURL returns the normal form of a relay URL: https, the host in
// lowercase, an explicit port and a path (DefaultPath when there is none).
// A proof signs this form, so the client and the relay must agree on it.
func NormalizeURL(s string) (string, error) {
	u, err := url.Parse(s)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.User != nil || u.RawQuery != "" ||
		u.ForceQuery || u.Fragment != "" || u.Opaque != "" || u.Hostname() == "" {
		return "", ErrBadURL
	}
	port := u.Port()
	if port == "" {
		port = "443"
	}
	if path := u.EscapedPath(); path == "" || path == "/" {
		u.Path, u.RawPath = DefaultPath, ""
	}
	u.Host = net.JoinHostPort(strings.ToLower(u.Hostname()), port)
	return u.String(), nil
}

func proofMessage(relayURL string, binding []byte) []byte {
	m := make([]byte, 0, len(authContext)+2+len(relayURL)+len(binding))
	m = append(m, authContext...)
	m = append(m, 0)
	m = append(m, relayURL...)
	m = append(m, 0)
	return append(m, binding...)
}

// SignProof signs the proof of a node key for one connection to one relay.
// relayURL must be in the form NormalizeURL returns.
func SignProof(key ed25519.PrivateKey, relayURL string, binding []byte) [sigLen]byte {
	var sig [sigLen]byte
	copy(sig[:], ed25519.Sign(key, proofMessage(relayURL, binding)))
	return sig
}

// VerifyProof reports whether sig is the proof of node for relayURL and the
// binding of this connection.
func VerifyProof(node transport.NodeID, sig [sigLen]byte, relayURL string, binding []byte) bool {
	if len(binding) != BindingLen {
		return false
	}
	return ed25519.Verify(node[:], proofMessage(relayURL, binding), sig[:])
}

// NodeOf returns the node id of a key.
func NodeOf(key ed25519.PrivateKey) transport.NodeID {
	var n transport.NodeID
	copy(n[:], key.Public().(ed25519.PublicKey))
	return n
}
