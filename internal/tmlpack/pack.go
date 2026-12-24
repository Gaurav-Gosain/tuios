// Package tmlpack stores a TML file at the end of a runner, before any
// Mach-O signature. Only the builder needs to link the signing code.
package tmlpack

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"
	"os"

	"tuios.dev/tml"
)

const (
	Marker = "TML runner v1 for "
	magic  = "TMLAPP01"
	footer = sha256.Size + 4 + len(magic)
)

var errDamaged = errors.New("the embedded design is missing or damaged. Rebuild the app with tuios tml build")

// ReadFile is Read for the program at path.
func ReadFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	return Read(f, info.Size())
}

// Read verifies the footer and the design before the runner parses the file.
func Read(r io.ReaderAt, size int64) ([]byte, error) {
	var header [32]byte
	if _, err := r.ReadAt(header[:], 0); err != nil {
		return nil, errDamaged
	}
	if le.Uint32(header[:]) == macho64 {
		n := le.Uint32(header[20:])
		if n > 1<<20 {
			return nil, errDamaged
		}
		loads := make([]byte, n)
		if _, err := r.ReadAt(loads, 32); err != nil {
			return nil, errDamaged
		}
		m, err := parseLoads(loads)
		if err != nil || m.signature == nil {
			return nil, errDamaged
		}
		end := int64(le.Uint32(m.signature[8:]))
		if end+int64(le.Uint32(m.signature[12:])) != size {
			return nil, errDamaged
		}
		size = end
	}
	var tail [footer]byte
	if _, err := r.ReadAt(tail[:], size-int64(footer)); err != nil || string(tail[sha256.Size+4:]) != magic {
		return nil, errDamaged
	}
	n := int64(le.Uint32(tail[sha256.Size:]))
	if n <= 0 || n > int64(tml.PersonLimits().DocBytes) || n > size-int64(footer) {
		return nil, errDamaged
	}
	src := make([]byte, n)
	if _, err := r.ReadAt(src, size-int64(footer)-n); err != nil {
		return nil, errDamaged
	}
	sum := sha256.Sum256(src)
	if !bytes.Equal(sum[:], tail[:sha256.Size]) {
		return nil, errDamaged
	}
	return src, nil
}

var le = binary.LittleEndian

func appendDesign(runner, src []byte) []byte {
	sum := sha256.Sum256(src)
	data := append(runner, src...)
	data = append(data, sum[:]...)
	data = le.AppendUint32(data, uint32(len(src)))
	return append(data, magic...)
}
