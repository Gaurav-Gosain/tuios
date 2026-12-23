package tmlpack

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"tuios.dev/tml"
)

// Build consumes runner. The marker distinguishes raw runners for different
// platforms without linking three object file readers into tuios.
func Build(runner, src []byte, goos, arch string) ([]byte, error) {
	if len(src) == 0 || len(src) > tml.PersonLimits().DocBytes {
		return nil, errors.New("invalid design size. Check the TML file")
	}
	if !bytes.Contains(runner, []byte(Marker+goos+"/"+arch+".")) {
		return nil, errfmt.Errorf("wrong runner. Use the tml-runner for %s/%s", goos, arch)
	}
	if goos != "darwin" {
		return appendDesign(runner, src), nil
	}
	return signMac(runner, src)
}

// signMac replaces Go's arm64 signature, or adds a signature in the header
// padding left by the amd64 linker. Include the design in __LINKEDIT and
// finalize all load commands before hashing the first page.
func signMac(b, src []byte) ([]byte, error) {
	if len(b) < 32 || len(b) > 64<<20 || le.Uint32(b) != macho64 {
		return nil, invalidMachO
	}
	n := le.Uint32(b[20:])
	if n > uint32(len(b)-32) {
		return nil, invalidMachO
	}
	m, err := parseLoads(b[32 : 32+n])
	if err != nil {
		return nil, err
	}
	start := le.Uint64(m.linkedit[40:])
	if start < uint64(32+n) || start > uint64(len(b)) {
		return nil, invalidMachO
	}
	if m.signature != nil {
		off := le.Uint32(m.signature[8:])
		if uint64(off) < start || uint64(off)+uint64(le.Uint32(m.signature[12:])) != uint64(len(b)) {
			return nil, invalidMachO
		}
		b = b[:off]
	} else {
		if start < uint64(48+n) || !bytes.Equal(b[32+n:48+n], make([]byte, 16)) {
			return nil, invalidMachO
		}
		m.signature = b[32+n : 48+n]
		le.PutUint32(m.signature, lcCodeSignature)
		le.PutUint32(m.signature[4:], 16)
		le.PutUint32(b[16:], le.Uint32(b[16:])+1)
		le.PutUint32(b[20:], n+16)
	}

	// LC_CODE_SIGNATURE starts on a 16-byte boundary.
	padding := -(len(b) + len(src) + footer) & 15
	size := len(b) + padding + len(src) + footer
	sig := newSignature(size, le.Uint64(m.text[40:]), le.Uint64(m.text[48:]))
	le.PutUint32(m.signature[8:], uint32(size))
	le.PutUint32(m.signature[12:], uint32(len(sig)))
	length := uint64(size+len(sig)) - start
	le.PutUint64(m.linkedit[32:], length)
	le.PutUint64(m.linkedit[48:], length)
	code := appendDesign(append(b, make([]byte, padding)...), src)
	for off, slot := 0, hashStart; off < size; off, slot = off+page, slot+sha256.Size {
		sum := sha256.Sum256(code[off:min(off+page, size)])
		copy(sig[slot:], sum[:])
	}
	return append(code, sig...), nil
}

const (
	page            = 4096
	superHeader     = 20
	directoryHeader = 88
	identifier      = "tml-app\x00"
	hashStart       = superHeader + directoryHeader + len(identifier)
)

// A single CodeDirectory v0x20400 in an embedded signature SuperBlob.
// Unlike the Mach-O load commands, all signature integers are big-endian.
func newSignature(size int, textOffset, textSize uint64) []byte {
	pages := (size + page - 1) / page
	sig := make([]byte, hashStart+pages*sha256.Size)
	be := binary.BigEndian
	be.PutUint32(sig, 0xfade0cc0)
	be.PutUint32(sig[4:], uint32(len(sig)))
	be.PutUint32(sig[8:], 1)
	be.PutUint32(sig[16:], superHeader)
	cd := sig[superHeader:]
	be.PutUint32(cd, 0xfade0c02)
	be.PutUint32(cd[4:], uint32(len(cd)))
	be.PutUint32(cd[8:], 0x20400)
	be.PutUint32(cd[12:], 0x20002) // ad hoc, linker signed
	be.PutUint32(cd[16:], uint32(hashStart-superHeader))
	be.PutUint32(cd[20:], directoryHeader)
	be.PutUint32(cd[28:], uint32(pages))
	be.PutUint32(cd[32:], uint32(size))
	cd[36], cd[37], cd[39] = sha256.Size, 2, 12
	be.PutUint64(cd[64:], textOffset)
	be.PutUint64(cd[72:], textSize)
	be.PutUint64(cd[80:], 1) // main executable
	copy(cd[directoryHeader:], identifier)
	return sig
}
