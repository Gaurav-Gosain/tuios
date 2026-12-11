package x11fwd

import (
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"io"
)

type setupRequest struct {
	order        binary.ByteOrder
	orderByte    byte
	major, minor uint16
	name         string
	data         []byte
}

const maxSetupAuth = 1 << 10

var errBadSetup = errors.New("the X client sent a setup request this relay cannot read")

func pad4(n int) int { return (4 - n%4) % 4 }

func readSetup(r io.Reader) (setupRequest, error) {
	var head [12]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return setupRequest{}, err
	}
	var req setupRequest
	switch head[0] {
	case 'B':
		req.order = binary.BigEndian
	case 'l':
		req.order = binary.LittleEndian
	default:
		return setupRequest{}, errBadSetup
	}
	req.orderByte = head[0]
	req.major = req.order.Uint16(head[2:])
	req.minor = req.order.Uint16(head[4:])
	nameLen := int(req.order.Uint16(head[6:]))
	dataLen := int(req.order.Uint16(head[8:]))
	if nameLen > maxSetupAuth || dataLen > maxSetupAuth {
		return setupRequest{}, errBadSetup
	}
	rest := make([]byte, nameLen+pad4(nameLen)+dataLen+pad4(dataLen))
	if _, err := io.ReadFull(r, rest); err != nil {
		return setupRequest{}, err
	}
	req.name = string(rest[:nameLen])
	off := nameLen + pad4(nameLen)
	req.data = rest[off : off+dataLen]
	return req, nil
}

func (req setupRequest) encode() []byte {
	n, d := len(req.name), len(req.data)
	out := make([]byte, 12, 12+n+pad4(n)+d+pad4(d))
	out[0] = req.orderByte
	req.order.PutUint16(out[2:], req.major)
	req.order.PutUint16(out[4:], req.minor)
	req.order.PutUint16(out[6:], uint16(n))
	req.order.PutUint16(out[8:], uint16(d))
	out = append(out, req.name...)
	out = append(out, make([]byte, pad4(n))...)
	out = append(out, req.data...)
	out = append(out, make([]byte, pad4(d))...)
	return out
}

func (req setupRequest) matches(cookie []byte) bool {
	return req.name == MagicCookie && len(cookie) > 0 && subtle.ConstantTimeCompare(req.data, cookie) == 1
}

func refusal(req setupRequest, reason string) []byte {
	n := len(reason)
	if n > 255 {
		reason, n = reason[:255], 255
	}
	out := make([]byte, 8, 8+n+pad4(n))
	out[0] = 0
	out[1] = byte(n)
	req.order.PutUint16(out[2:], req.major)
	req.order.PutUint16(out[4:], req.minor)
	req.order.PutUint16(out[6:], uint16((n+pad4(n))/4))
	out = append(out, reason...)
	out = append(out, make([]byte, pad4(n))...)
	return out
}
