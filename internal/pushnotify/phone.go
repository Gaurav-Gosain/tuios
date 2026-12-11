package pushnotify

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"strings"
)

// PhoneKey is the receiving side of Web Push: a phone's P-256 key and its
// 16-byte authentication secret. register-push takes its public half,
// P256dh and Auth. Decrypt opens what the daemon sends to it.
type PhoneKey struct {
	Private *ecdh.PrivateKey
	Secret  []byte
}

// NewPhoneKey makes a new key and authentication secret.
func NewPhoneKey() (*PhoneKey, error) {
	priv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	secret := make([]byte, authLen)
	if _, err := rand.Read(secret); err != nil {
		return nil, err
	}
	return &PhoneKey{Private: priv, Secret: secret}, nil
}

// P256dh is the public key as register-push takes it: the uncompressed
// point, base64url without padding.
func (k *PhoneKey) P256dh() string {
	return base64.RawURLEncoding.EncodeToString(k.Private.PublicKey().Bytes())
}

// Auth is the authentication secret, base64url without padding.
func (k *PhoneKey) Auth() string { return base64.RawURLEncoding.EncodeToString(k.Secret) }

// Marshal is the key and the secret as one line of text, for a keystore:
// the private scalar and the secret, base64url, with a dot between them.
func (k *PhoneKey) Marshal() []byte {
	return []byte(base64.RawURLEncoding.EncodeToString(k.Private.Bytes()) + "." + k.Auth())
}

// ParsePhoneKey reads what Marshal wrote.
func ParsePhoneKey(data []byte) (*PhoneKey, error) {
	priv64, secret64, ok := strings.Cut(strings.TrimSpace(string(data)), ".")
	if !ok {
		return nil, errors.New("not a phone key")
	}
	raw, err := DecodeKey(priv64)
	if err != nil {
		return nil, errors.New("not a phone key")
	}
	priv, err := ecdh.P256().NewPrivateKey(raw)
	if err != nil {
		return nil, errors.New("not a P-256 private key")
	}
	secret, err := DecodeKey(secret64)
	if err != nil || len(secret) != authLen {
		return nil, errors.New("the authentication secret is not 16 bytes")
	}
	return &PhoneKey{Private: priv, Secret: secret}, nil
}

// Decrypt opens a push body that Encrypt made for this key: one aes128gcm
// record (RFC 8188) with the sender's key as its key id, encrypted per RFC
// 8291. It removes the padding and the delimiter. A body that is not such a
// record, or that was made for another key, is an error.
func Decrypt(k *PhoneKey, body []byte) ([]byte, error) {
	const head = saltLen + 4 + 1
	if len(body) < head+p256PointLen+16 {
		return nil, errors.New("the body is shorter than an aes128gcm record")
	}
	salt := body[:saltLen]
	rs := binary.BigEndian.Uint32(body[saltLen : saltLen+4])
	if int(body[saltLen+4]) != p256PointLen {
		return nil, errors.New("the key id is not a P-256 point")
	}
	asBytes := body[head : head+p256PointLen]
	ct := body[head+p256PointLen:]
	if rs < 18 || uint32(len(ct)) > rs {
		return nil, errors.New("the body is not one record")
	}
	asPublic, err := ecdh.P256().NewPublicKey(asBytes)
	if err != nil {
		return nil, errors.New("the key id is not a point on P-256")
	}
	ecdhSecret, err := k.Private.ECDH(asPublic)
	if err != nil {
		return nil, err
	}
	keyInfo := "WebPush: info\x00" + string(k.Private.PublicKey().Bytes()) + string(asBytes)
	ikm, err := hkdf.Key(sha256.New, ecdhSecret, k.Secret, keyInfo, 32)
	if err != nil {
		return nil, err
	}
	prk, err := hkdf.Extract(sha256.New, ikm, salt)
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	plain, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		return nil, errors.New("the body does not open with this key")
	}
	plain = bytes.TrimRight(plain, "\x00")
	if len(plain) == 0 || plain[len(plain)-1] != 0x02 {
		return nil, errors.New("the record has no last-record delimiter")
	}
	return plain[:len(plain)-1], nil
}

// DecodeBody gives the aes128gcm body of a push as a UnifiedPush
// distributor handed it over: as it came, or base64 encoded, as ntfy hands a
// binary body over.
func DecodeBody(msg []byte) []byte {
	if len(msg) >= saltLen+5+p256PointLen && msg[saltLen+4] == p256PointLen && msg[saltLen+5] == 4 {
		return msg
	}
	s := strings.TrimSpace(string(msg))
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(s); err == nil {
			return b
		}
	}
	return msg
}
