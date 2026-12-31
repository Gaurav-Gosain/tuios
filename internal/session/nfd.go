package session

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/binary"
	"io"
	"sync"
)

//go:embed nfd_table.bin.gz
var nfdTableGZ []byte

var (
	nfdOnce   sync.Once
	nfdDecomp map[rune][]rune
	nfdCCC    map[rune]uint8
)

func decodeNFDTable(gz []byte) (map[rune][]rune, map[rune]uint8) {
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		panic("session: load nfd table: gzip header: " + err.Error())
	}
	raw, err := io.ReadAll(zr)
	closeErr := zr.Close()
	if err != nil {
		panic("session: load nfd table: gzip read: " + err.Error())
	}
	if closeErr != nil {
		panic("session: load nfd table: gzip close: " + closeErr.Error())
	}
	br := bytes.NewReader(raw)
	count, err := binary.ReadUvarint(br)
	if err != nil {
		panic("session: load nfd table: read decomp count: " + err.Error())
	}
	decomp := make(map[rune][]rune, count)
	pool := make([]rune, 0, count*3)
	var prev rune
	for range count {
		delta, err := binary.ReadUvarint(br)
		if err != nil {
			panic("session: load nfd table: read decomp delta: " + err.Error())
		}
		prev += rune(delta)
		n, err := binary.ReadUvarint(br)
		if err != nil {
			panic("session: load nfd table: read decomp len: " + err.Error())
		}
		start := len(pool)
		for range n {
			v, err := binary.ReadUvarint(br)
			if err != nil {
				panic("session: load nfd table: read decomp rune: " + err.Error())
			}
			pool = append(pool, rune(v))
		}
		decomp[prev] = pool[start:len(pool):len(pool)]
	}
	cccCount, err := binary.ReadUvarint(br)
	if err != nil {
		panic("session: load nfd table: read ccc count: " + err.Error())
	}
	ccc := make(map[rune]uint8, cccCount)
	prev = 0
	for range cccCount {
		delta, err := binary.ReadUvarint(br)
		if err != nil {
			panic("session: load nfd table: read ccc delta: " + err.Error())
		}
		prev += rune(delta)
		b, err := br.ReadByte()
		if err != nil {
			panic("session: load nfd table: read ccc class: " + err.Error())
		}
		ccc[prev] = b
	}
	if br.Len() != 0 {
		panic("session: load nfd table: unexpected trailing bytes")
	}
	return decomp, ccc
}

func loadNFDTable() {
	nfdOnce.Do(func() {
		nfdDecomp, nfdCCC = decodeNFDTable(nfdTableGZ)
	})
}

func nfdString(s string) string {
	ascii := true
	for i := range len(s) {
		if s[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return s
	}
	loadNFDTable()
	out := make([]rune, 0, len(s))
	for _, r := range s {
		if r >= 0xAC00 && r <= 0xD7A3 {
			idx := r - 0xAC00
			out = append(out, 0x1100+idx/588, 0x1161+(idx%588)/28)
			if t := idx % 28; t != 0 {
				out = append(out, 0x11A7+t)
			}
			continue
		}
		if d := nfdDecomp[r]; d != nil {
			out = append(out, d...)
			continue
		}
		out = append(out, r)
	}
	for i := 1; i < len(out); i++ {
		c := nfdCCC[out[i]]
		if c == 0 {
			continue
		}
		for j := i; j > 0; j-- {
			p := nfdCCC[out[j-1]]
			if p == 0 || p <= c {
				break
			}
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return string(out)
}
