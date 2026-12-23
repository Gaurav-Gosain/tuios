package tmlpack

import (
	"bytes"
	"errors"
)

const (
	macho64         = 0xfeedfacf
	lcSegment64     = 0x19
	lcCodeSignature = 0x1d
)

var invalidMachO = errors.New("invalid Mach-O runner. Get a new copy of the runner")

type machLoads struct {
	text, linkedit, signature []byte
}

// Keep slices of the original load commands so the builder can update them
// in place. Go runners are thin, little-endian Mach-O 64 executables.
func parseLoads(b []byte) (machLoads, error) {
	var m machLoads
	for len(b) != 0 {
		if len(b) < 8 {
			return m, invalidMachO
		}
		size := le.Uint32(b[4:])
		if size < 8 || uint64(size) > uint64(len(b)) {
			return m, invalidMachO
		}
		cmd := b[:size]
		switch le.Uint32(cmd) {
		case lcCodeSignature:
			if size != 16 || m.signature != nil {
				return m, invalidMachO
			}
			m.signature = cmd
		case lcSegment64:
			if size < 72 {
				return m, invalidMachO
			}
			switch string(bytes.TrimRight(cmd[8:24], "\x00")) {
			case "__TEXT":
				m.text = cmd
			case "__LINKEDIT":
				m.linkedit = cmd
			}
		}
		b = b[size:]
	}
	if m.linkedit == nil || m.text == nil {
		return m, invalidMachO
	}
	return m, nil
}
