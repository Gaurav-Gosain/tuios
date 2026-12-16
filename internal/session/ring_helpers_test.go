package session

import "github.com/Gaurav-Gosain/tuios/internal/ring"

func ringHolding(s string) *ring.Bytes {
	r := ring.NewBytes(outputRingMax)
	r.Write([]byte(s))
	return r
}

func (p *PTY) ringBytes() []byte {
	return p.output.AppendTo(nil, 0, p.output.Len())
}
