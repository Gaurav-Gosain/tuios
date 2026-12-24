package session

import "github.com/Gaurav-Gosain/tuios/internal/units"

const memoryLowBytes = 2 << 30

type memoryRead struct {
	available, total int64
}

func (m memoryRead) low() bool {
	return m.total > 0 && m.available < min(memoryLowBytes, m.total/10)
}

func (m memoryRead) words() string {
	return "Memory is low: " + units.Bytes(m.available) + " of " + units.Bytes(m.total) + " is free."
}
