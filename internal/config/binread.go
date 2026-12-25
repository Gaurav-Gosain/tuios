package config

import (
	"bytes"
	"compress/gzip"
	"io"
)

type binReader struct {
	s string
	i int
}

func newGZBinReader(gzBytes []byte) binReader {
	gz, err := gzip.NewReader(bytes.NewReader(gzBytes))
	if err != nil {
		panic(err)
	}
	raw, err := io.ReadAll(gz)
	_ = gz.Close()
	if err != nil {
		panic(err)
	}
	return binReader{s: string(raw)}
}

func (r *binReader) uvarint() uint64 {
	var v uint64
	var s uint
	for {
		b := r.s[r.i]
		r.i++
		if b < 0x80 {
			return v | uint64(b)<<s
		}
		v |= uint64(b&0x7f) << s
		s += 7
	}
}

func (r *binReader) byte() byte {
	b := r.s[r.i]
	r.i++
	return b
}

func (r *binReader) str() string {
	n := int(r.uvarint())
	if n == 0 {
		return ""
	}
	v := r.s[r.i : r.i+n]
	r.i += n
	return v
}

func (r *binReader) strs() []string {
	n := int(r.uvarint())
	if n == 0 {
		return nil
	}
	out := make([]string, n)
	for i := range out {
		out[i] = r.str()
	}
	return out
}
