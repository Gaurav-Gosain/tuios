//go:build ignore

// gen writes Go Mono and Go Mono Bold, gzipped, from the golang.org/x/image
// version in go.mod. Run it from the repository root after changing that
// version:
//
//	go run ./shot/fonts/gen.go
//
// TrueType bytecode hinting (glyf instructions, fpgm, prep, cvt, gasp),
// postscript glyph names, and duplicate name records are stripped because
// golang.org/x/image/font/sfnt renders directly from the outlines without a
// TrueType VM. The stripped Go-Mono.ttf.gz is written to both shot/fonts and
// sketch/raster/fonts so the linker deduplicates the embedded bytes.
package main

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"fmt"
	"os"
	"sort"

	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/gomonobold"
)

func main() {
	for name, ttf := range map[string][]byte{
		"Go-Mono.ttf.gz":      gomono.TTF,
		"Go-Mono-Bold.ttf.gz": gomonobold.TTF,
	} {
		stripped := stripTTF(ttf)
		var buf bytes.Buffer
		zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
		if err != nil {
			panic(err)
		}
		if _, err := zw.Write(stripped); err != nil {
			panic(err)
		}
		if err := zw.Close(); err != nil {
			panic(err)
		}
		if err := os.WriteFile("shot/fonts/"+name, buf.Bytes(), 0o644); err != nil {
			panic(err)
		}
		if name == "Go-Mono.ttf.gz" {
			if err := os.WriteFile("sketch/raster/fonts/"+name, buf.Bytes(), 0o644); err != nil {
				panic(err)
			}
		}
		fmt.Printf("%s: %d -> %d raw -> %d gz bytes\n", name, len(ttf), len(stripped), buf.Len())
	}
}

func tableChecksum(b []byte) uint32 {
	var sum uint32
	for i := 0; i < len(b); i += 4 {
		var w [4]byte
		copy(w[:], b[i:])
		sum += binary.BigEndian.Uint32(w[:])
	}
	return sum
}

func trimNameTable(nb []byte) []byte {
	if len(nb) < 6 {
		return nb
	}
	cnt := int(binary.BigEndian.Uint16(nb[2:4]))
	soff := int(binary.BigEndian.Uint16(nb[4:6]))
	type rec struct {
		pid, eid, lid, nid uint16
		data               []byte
	}
	var kept []rec
	for i := range cnt {
		off := 6 + i*12
		if off+12 > len(nb) {
			break
		}
		pid := binary.BigEndian.Uint16(nb[off : off+2])
		eid := binary.BigEndian.Uint16(nb[off+2 : off+4])
		lid := binary.BigEndian.Uint16(nb[off+4 : off+6])
		nid := binary.BigEndian.Uint16(nb[off+6 : off+8])
		slen := int(binary.BigEndian.Uint16(nb[off+8 : off+10]))
		roff := int(binary.BigEndian.Uint16(nb[off+10 : off+12]))
		keep := false
		if pid == 3 && (nid == 0 || nid == 1 || nid == 2 || nid == 4 || nid == 6 || nid == 13) {
			keep = true
		}
		if pid == 1 && (nid == 0 || nid == 1 || nid == 2 || nid == 4 || nid == 6) {
			keep = true
		}
		if !keep || soff+roff+slen > len(nb) {
			continue
		}
		kept = append(kept, rec{pid, eid, lid, nid, nb[soff+roff : soff+roff+slen]})
	}
	newSoff := 6 + len(kept)*12
	out := make([]byte, newSoff)
	binary.BigEndian.PutUint16(out[0:2], 0)
	binary.BigEndian.PutUint16(out[2:4], uint16(len(kept)))
	binary.BigEndian.PutUint16(out[4:6], uint16(newSoff))
	var strs []byte
	for i, r := range kept {
		off := 6 + i*12
		binary.BigEndian.PutUint16(out[off:off+2], r.pid)
		binary.BigEndian.PutUint16(out[off+2:off+4], r.eid)
		binary.BigEndian.PutUint16(out[off+4:off+6], r.lid)
		binary.BigEndian.PutUint16(out[off+6:off+8], r.nid)
		binary.BigEndian.PutUint16(out[off+8:off+10], uint16(len(r.data)))
		binary.BigEndian.PutUint16(out[off+10:off+12], uint16(len(strs)))
		strs = append(strs, r.data...)
	}
	return append(out, strs...)
}

func stripTTF(raw []byte) []byte {
	numTables := int(binary.BigEndian.Uint16(raw[4:6]))
	tables := make(map[string][]byte, numTables)
	for i := range numTables {
		off := 12 + i*16
		tag := string(raw[off : off+4])
		toff := binary.BigEndian.Uint32(raw[off+8 : off+12])
		tlen := binary.BigEndian.Uint32(raw[off+12 : off+16])
		tables[tag] = raw[toff : toff+tlen]
	}
	head := append([]byte(nil), tables["head"]...)
	idxFmt := int16(binary.BigEndian.Uint16(head[50:52]))
	numGlyphs := int(binary.BigEndian.Uint16(tables["maxp"][4:6]))
	loca := tables["loca"]
	offs := make([]uint32, numGlyphs+1)
	if idxFmt == 0 {
		for i := range offs {
			offs[i] = uint32(binary.BigEndian.Uint16(loca[i*2:i*2+2])) * 2
		}
	} else {
		for i := range offs {
			offs[i] = binary.BigEndian.Uint32(loca[i*4 : i*4+4])
		}
	}
	glyf := tables["glyf"]
	var newGlyf []byte
	newOffs := make([]uint32, numGlyphs+1)
	for i := range numGlyphs {
		newOffs[i] = uint32(len(newGlyf))
		s, e := offs[i], offs[i+1]
		if s == e {
			continue
		}
		g := glyf[s:e]
		nc := int16(binary.BigEndian.Uint16(g[0:2]))
		if nc >= 0 {
			instOff := 10 + 2*int(nc)
			instLen := int(binary.BigEndian.Uint16(g[instOff : instOff+2]))
			newGlyf = append(newGlyf, g[:instOff]...)
			newGlyf = append(newGlyf, 0, 0)
			newGlyf = append(newGlyf, g[instOff+2+instLen:]...)
		} else {
			newGlyf = append(newGlyf, g...)
		}
		if len(newGlyf)%2 != 0 {
			newGlyf = append(newGlyf, 0)
		}
	}
	newOffs[numGlyphs] = uint32(len(newGlyf))
	var newLoca []byte
	if newOffs[numGlyphs] < 0x20000 {
		binary.BigEndian.PutUint16(head[50:52], 0)
		newLoca = make([]byte, len(newOffs)*2)
		for i, o := range newOffs {
			binary.BigEndian.PutUint16(newLoca[i*2:i*2+2], uint16(o/2))
		}
	} else {
		binary.BigEndian.PutUint16(head[50:52], 1)
		newLoca = make([]byte, len(newOffs)*4)
		for i, o := range newOffs {
			binary.BigEndian.PutUint32(newLoca[i*4:i*4+4], o)
		}
	}
	binary.BigEndian.PutUint32(head[8:12], 0)
	newPost := make([]byte, 32)
	binary.BigEndian.PutUint32(newPost[0:4], 0x00030000)
	copy(newPost[4:], tables["post"][4:32])
	keep := map[string][]byte{
		"OS/2": tables["OS/2"],
		"cmap": tables["cmap"],
		"glyf": newGlyf,
		"head": head,
		"hhea": tables["hhea"],
		"hmtx": tables["hmtx"],
		"loca": newLoca,
		"maxp": tables["maxp"],
		"name": trimNameTable(tables["name"]),
		"post": newPost,
	}
	tags := make([]string, 0, len(keep))
	for t := range keep {
		if len(keep[t]) > 0 {
			tags = append(tags, t)
		}
	}
	sort.Strings(tags)
	nt := uint16(len(tags))
	sr := uint16(16)
	es := uint16(0)
	for sr*2 <= nt*16 {
		sr *= 2
		es++
	}
	rs := nt*16 - sr
	out := make([]byte, 12+int(nt)*16)
	binary.BigEndian.PutUint32(out[0:4], 0x00010000)
	binary.BigEndian.PutUint16(out[4:6], nt)
	binary.BigEndian.PutUint16(out[6:8], sr)
	binary.BigEndian.PutUint16(out[8:10], es)
	binary.BigEndian.PutUint16(out[10:12], rs)
	dataOff := uint32(len(out))
	var body []byte
	headOffset := 0
	for i, tag := range tags {
		d := keep[tag]
		if tag == "head" {
			headOffset = int(dataOff) + len(body)
		}
		off := 12 + i*16
		copy(out[off:off+4], tag)
		binary.BigEndian.PutUint32(out[off+4:off+8], tableChecksum(d))
		binary.BigEndian.PutUint32(out[off+8:off+12], dataOff+uint32(len(body)))
		binary.BigEndian.PutUint32(out[off+12:off+16], uint32(len(d)))
		body = append(body, d...)
		for len(body)%4 != 0 {
			body = append(body, 0)
		}
	}
	out = append(out, body...)
	adj := uint32(0xB1B0AFBA) - tableChecksum(out)
	binary.BigEndian.PutUint32(out[headOffset+8:headOffset+12], adj)
	return out
}
