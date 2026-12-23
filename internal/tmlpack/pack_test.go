package tmlpack

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"testing"
)

func TestReadDesign(t *testing.T) {
	doc := []byte("<tml/>")
	app, err := Build([]byte(Marker+"linux/amd64."), doc, "linux", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	read := func(b []byte) ([]byte, error) {
		return Read(bytes.NewReader(b), int64(len(b)))
	}
	if data, err := read(app); err != nil || !bytes.Equal(data, doc) {
		t.Fatalf("design = %q, %v", data, err)
	}
	for n := range len(app) {
		if _, err := read(app[:n]); !errors.Is(err, damaged) {
			t.Fatalf("cut to %d bytes: %v", n, err)
		}
	}
	for i := len(app) - footer - len(doc); i < len(app); i++ {
		app[i] ^= 0xff
		if _, err := read(app); !errors.Is(err, damaged) {
			t.Fatalf("changed byte %d: %v", i, err)
		}
		app[i] ^= 0xff
	}
	if _, err := Build(app, doc, "linux", "arm64"); err == nil {
		t.Fatal("accepted wrong architecture")
	}
}

func TestMacSignature(t *testing.T) {
	for _, signed := range []bool{true, false} {
		// Thin Mach-O with two segments and either an existing signature
		// or enough padding for the new load command.
		b := make([]byte, 2*page)
		le.PutUint32(b, macho64)
		le.PutUint32(b[16:], 2)
		le.PutUint32(b[20:], 144)
		for i, name := range []string{"__TEXT", "__LINKEDIT"} {
			cmd := b[32+72*i:]
			le.PutUint32(cmd, lcSegment64)
			le.PutUint32(cmd[4:], 72)
			copy(cmd[8:], name)
			le.PutUint64(cmd[40:], uint64(i*page))
			le.PutUint64(cmd[48:], page)
		}
		if signed {
			le.PutUint32(b[16:], 3)
			le.PutUint32(b[20:], 160)
			le.PutUint32(b[176:], lcCodeSignature)
			le.PutUint32(b[180:], 16)
			le.PutUint32(b[184:], 2*page-64)
			le.PutUint32(b[188:], 64)
		}
		doc := bytes.Repeat([]byte("d"), page+71)
		app, err := signMac(b, doc)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := Read(bytes.NewReader(app), int64(len(app))); err != nil || !bytes.Equal(got, doc) {
			t.Fatalf("read signed app: %v", err)
		}
		end := int(le.Uint32(app[184:]))
		if end%16 != 0 || le.Uint64(app[104+48:]) != uint64(len(app)-page) {
			t.Fatal("incorrect signature alignment or linkedit size")
		}
		cd := app[end+20:]
		if binary.BigEndian.Uint32(cd[32:]) != uint32(end) {
			t.Fatal("signature does not cover the design")
		}
		hashes := cd[binary.BigEndian.Uint32(cd[16:]):]
		for off := 0; off < end; off += page {
			sum := sha256.Sum256(app[off:min(end, off+page)])
			if !bytes.Equal(hashes[:32], sum[:]) {
				t.Fatalf("page at %d has a wrong hash", off)
			}
			hashes = hashes[32:]
		}
	}
}
