package transport

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"errors"
	"math/big"
	"strings"
	"time"
)

// Pin is the SHA-256 of a server's DER SubjectPublicKeyInfo. A client that
// holds a Pin accepts only the server key it names. There is no certificate
// authority: the pin reaches the client once, through a channel it already
// trusts (the SSH bootstrap), as a known_hosts line does.
type Pin [sha256.Size]byte

const pinPrefix = "SHA256:"

// String renders the pin as "SHA256:" and unpadded base64, the form
// ssh-keygen prints for a key fingerprint.
func (p Pin) String() string {
	return pinPrefix + base64.RawStdEncoding.EncodeToString(p[:])
}

// IsZero reports an unset pin.
func (p Pin) IsZero() bool { return p == Pin{} }

// ErrBadPin reports text that is not a pin.
var ErrBadPin = errors.New("trp: a pin is SHA256: and 43 base64 characters")

// ParsePin reads the String form of a pin.
func ParsePin(s string) (Pin, error) {
	var p Pin
	rest, ok := strings.CutPrefix(s, pinPrefix)
	if !ok || len(rest) != base64.RawStdEncoding.EncodedLen(sha256.Size) {
		return p, ErrBadPin
	}
	n, err := base64.RawStdEncoding.Strict().Decode(p[:], []byte(rest))
	if err != nil || n != sha256.Size {
		return Pin{}, ErrBadPin
	}
	return p, nil
}

// PinOf returns the pin of a DER SubjectPublicKeyInfo.
func PinOf(spki []byte) Pin { return sha256.Sum256(spki) }

// Identity is a server's long-lived key and the self-signed certificate that
// carries it in TLS. Only the key matters: clients check the pin of the key
// and ignore every other certificate field.
type Identity struct {
	Key  ed25519.PrivateKey
	cert tls.Certificate
	pin  Pin
}

// NewIdentity wraps a server key. Pass the key the server keeps on disk, so
// its pin stays the same across restarts.
func NewIdentity(key ed25519.PrivateKey) (*Identity, error) {
	if len(key) != ed25519.PrivateKeySize {
		return nil, errors.New("trp: the server key is not an ed25519 private key")
	}
	pub := key.Public().(ed25519.PublicKey)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "tuios"},
		NotBefore:    time.Unix(0, 0),
		NotAfter:     time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, key)
	if err != nil {
		return nil, err
	}
	spki, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return nil, err
	}
	return &Identity{
		Key:  key,
		cert: tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key},
		pin:  PinOf(spki),
	}, nil
}

// GenerateIdentity makes a new random server key.
func GenerateIdentity() (*Identity, error) {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	return NewIdentity(key)
}

// TLSCertificate is the self-signed certificate of the key, for a TLS
// server that is not a TRP server, such as a relay that clients pin.
func (id *Identity) TLSCertificate() tls.Certificate { return id.cert }

// Pin is the pin clients use for this identity.
func (id *Identity) Pin() Pin { return id.pin }

func (id *Identity) serverTLS() *tls.Config {
	return &tls.Config{
		Certificates:     []tls.Certificate{id.cert},
		NextProtos:       []string{ALPN},
		MinVersion:       tls.VersionTLS13,
		ClientAuth:       tls.NoClientCert,
		CurvePreferences: []tls.CurveID{tls.X25519MLKEM768, tls.X25519},
	}
}

func clientTLS(pin Pin, serverName string, cache tls.ClientSessionCache) *tls.Config {
	return &tls.Config{
		ServerName:         serverName,
		NextProtos:         []string{ALPN},
		MinVersion:         tls.VersionTLS13,
		CurvePreferences:   []tls.CurveID{tls.X25519MLKEM768},
		InsecureSkipVerify: true, //nolint:gosec // the server key is pinned in VerifyConnection
		ClientSessionCache: cache,
		VerifyConnection: func(cs tls.ConnectionState) error {
			return checkPeer(pin, cs)
		},
	}
}

func checkPeer(pin Pin, cs tls.ConnectionState) error {
	if cs.NegotiatedProtocol != ALPN {
		return ErrALPN
	}
	if len(cs.PeerCertificates) == 0 {
		return ErrPinMismatch
	}
	got := PinOf(cs.PeerCertificates[0].RawSubjectPublicKeyInfo)
	if subtle.ConstantTimeCompare(got[:], pin[:]) != 1 {
		return ErrPinMismatch
	}
	return nil
}
