package relay

import (
	"crypto/ed25519"
	"encoding/binary"
	"errors"
	"time"

	"tuios.dev/trp/transport"
)

// TicketLen is the length of a ticket.
const TicketLen = 1 + 32 + 32 + 8 + 64

const (
	ticketVersion = 1
	ticketContext = "tuios-relay-ticket/1"
	// TicketLifetime is the expiry a server gives a ticket.
	TicketLifetime = 30 * 24 * time.Hour
)

// Ticket errors.
var (
	ErrTicketMalformed = errors.New("trp/relay: a ticket is 137 bytes of version 1")
	ErrTicketSignature = errors.New("trp/relay: the ticket signature is not valid")
	ErrTicketSubject   = errors.New("trp/relay: the ticket is for another node")
	ErrTicketExpired   = errors.New("trp/relay: the ticket expired")
	ErrTicketIssuer    = errors.New("trp/relay: the ticket issuer is not homed here")
)

// Ticket lets one client key (Subject) send to one homed server (Issuer)
// through a relay. The server signs it with its node key. It is not access
// to the server: the server still checks the pin and the SSH key proof.
type Ticket struct {
	Issuer  transport.NodeID
	Subject transport.NodeID
	Expiry  time.Time
	sig     [sigLen]byte
	signed  []byte
}

func ticketMessage(b []byte) []byte {
	m := make([]byte, 0, len(ticketContext)+1+TicketLen-sigLen)
	m = append(m, ticketContext...)
	m = append(m, 0)
	return append(m, b[:TicketLen-sigLen]...)
}

// IssueTicket makes a ticket by the server key for subject, valid until
// expiry.
func IssueTicket(key ed25519.PrivateKey, subject transport.NodeID, expiry time.Time) []byte {
	b := make([]byte, 0, TicketLen)
	b = append(b, ticketVersion)
	issuer := NodeOf(key)
	b = append(b, issuer[:]...)
	b = append(b, subject[:]...)
	b = binary.BigEndian.AppendUint64(b, uint64(max(expiry.Unix(), 0)))
	return append(b, ed25519.Sign(key, ticketMessage(b))...)
}

// ParseTicket reads the fields of a ticket. It does not check the
// signature: Verify does, after the cheap checks.
func ParseTicket(b []byte) (Ticket, error) {
	var t Ticket
	if len(b) != TicketLen || b[0] != ticketVersion {
		return t, ErrTicketMalformed
	}
	copy(t.Issuer[:], b[1:33])
	copy(t.Subject[:], b[33:65])
	exp := binary.BigEndian.Uint64(b[65:73])
	if exp > 1<<62 {
		return Ticket{}, ErrTicketMalformed
	}
	t.Expiry = time.Unix(int64(exp), 0)
	copy(t.sig[:], b[73:])
	t.signed = b
	return t, nil
}

// Verify checks that the ticket lets subject send at now, and its
// signature. It checks the signature last, so a ticket for another node
// costs no signature check.
func (t Ticket) Verify(subject transport.NodeID, now time.Time) error {
	if t.Subject != subject {
		return ErrTicketSubject
	}
	if !now.Before(t.Expiry) {
		return ErrTicketExpired
	}
	if len(t.signed) != TicketLen || !ed25519.Verify(t.Issuer[:], ticketMessage(t.signed), t.sig[:]) {
		return ErrTicketSignature
	}
	return nil
}
