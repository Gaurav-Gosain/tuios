package session

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"time"

	"golang.org/x/crypto/ssh"
)

// TokenTTL is how long a resume token stays valid.
const TokenTTL = 24 * time.Hour

// SessionID names one session on a server. It outlives connections.
type SessionID [16]byte

// NewSessionID returns a random session id.
func NewSessionID() SessionID {
	var id SessionID
	_, _ = rand.Read(id[:])
	return id
}

// TokenKey signs and checks resume tokens. Only the server holds it.
type TokenKey [32]byte

// NewTokenKey returns a random key. A server that keeps it across restarts
// keeps its clients' tokens valid.
func NewTokenKey() *TokenKey {
	var k TokenKey
	_, _ = rand.Read(k[:])
	return &k
}

const (
	tokenVersion = 1
	tokenLen     = 1 + 8 + 16 + 32 + 32
)

// ErrBadToken reports a resume token that is malformed, forged, expired or
// bound to another key.
var ErrBadToken = errors.New("trp: the resume token is not valid")

// Token is the content of a valid resume token.
type Token struct {
	Session SessionID
	KeyHash [32]byte
	Expiry  time.Time
}

// Mint makes a token for session, bound to key, valid until expiry. The
// token is version, expiry, session, SHA-256 of the key, and an HMAC-SHA256
// of all of that. It is useless without the key: a client must still prove
// the key on the new connection.
func (k *TokenKey) Mint(session SessionID, key ssh.PublicKey, expiry time.Time) []byte {
	return k.mint(session, keyHash(key), expiry)
}

// MintFor makes a token for session, bound to the principal p: its SSH key,
// or its agent token.
func (k *TokenKey) MintFor(session SessionID, p Principal, expiry time.Time) []byte {
	return k.mint(session, principalHash(p), expiry)
}

func (k *TokenKey) mint(session SessionID, h [32]byte, expiry time.Time) []byte {
	b := make([]byte, 0, tokenLen)
	b = append(b, tokenVersion)
	b = binary.BigEndian.AppendUint64(b, uint64(expiry.Unix()))
	b = append(b, session[:]...)
	b = append(b, h[:]...)
	m := hmac.New(sha256.New, k[:])
	m.Write(b)
	return m.Sum(b)
}

// Check verifies a token's MAC and expiry and returns its content. It does
// not check the key: compare Token.KeyHash with the key the client proved.
func (k *TokenKey) Check(tok []byte, now time.Time) (Token, error) {
	if len(tok) != tokenLen || tok[0] != tokenVersion {
		return Token{}, ErrBadToken
	}
	body, mac := tok[:tokenLen-32], tok[tokenLen-32:]
	m := hmac.New(sha256.New, k[:])
	m.Write(body)
	if !hmac.Equal(m.Sum(nil), mac) {
		return Token{}, ErrBadToken
	}
	var t Token
	t.Expiry = time.Unix(int64(binary.BigEndian.Uint64(body[1:9])), 0)
	copy(t.Session[:], body[9:25])
	copy(t.KeyHash[:], body[25:57])
	if !now.Before(t.Expiry) {
		return Token{}, ErrBadToken
	}
	return t, nil
}

// BoundTo reports whether t was minted for key.
func (t Token) BoundTo(key ssh.PublicKey) bool {
	h := keyHash(key)
	return hmac.Equal(h[:], t.KeyHash[:])
}

// BoundToPrincipal reports whether t was minted for p. A token minted for an
// SSH key is never bound to an agent token, and the reverse.
func (t Token) BoundToPrincipal(p Principal) bool {
	h := principalHash(p)
	return hmac.Equal(h[:], t.KeyHash[:])
}

const agentTokenDomain = "tuios-trp-agent-token\x00"

func principalHash(p Principal) [32]byte {
	if p.Token != "" {
		return sha256.Sum256([]byte(agentTokenDomain + p.Token))
	}
	return keyHash(p.Key)
}
