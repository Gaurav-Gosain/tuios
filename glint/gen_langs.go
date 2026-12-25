//go:build ignore

package main

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
)

type dumpBlockPair struct {
	Open  string `json:"o"`
	Close string `json:"c"`
	Nest  bool   `json:"n,omitempty"`
	Cls   uint8  `json:"k,omitempty"`
}

type dumpStrKind struct {
	Open  string `json:"o"`
	Close string `json:"c"`
	Cls   uint8  `json:"k,omitempty"`
	Flags uint8  `json:"f,omitempty"`
}

type dumpKwGroup struct {
	Cls   uint8  `json:"c"`
	Words string `json:"w"`
	Role  uint8  `json:"r,omitempty"`
}

type dumpSigil struct {
	B     byte  `json:"b"`
	Cls   uint8 `json:"c"`
	First bool  `json:"f,omitempty"`
	Loose bool  `json:"l,omitempty"`
}

type dumpCodeSpec struct {
	Flags    uint64          `json:"fl,omitempty"`
	Line     []string        `json:"ln,omitempty"`
	Docs     []string        `json:"dc,omitempty"`
	LineCls  uint8           `json:"lc,omitempty"`
	Block    []dumpBlockPair `json:"bl,omitempty"`
	Strs     []dumpStrKind   `json:"st,omitempty"`
	Prefixes string          `json:"px,omitempty"`
	Kw       []dumpKwGroup   `json:"kw,omitempty"`
	CI       bool            `json:"ci,omitempty"`
	Extra    string          `json:"ex,omitempty"`
	StartX   string          `json:"sx,omitempty"`
	Ops      string          `json:"op,omitempty"`
	Punct    string          `json:"pu,omitempty"`
	LineStr  string          `json:"ls,omitempty"`
	MemberKw string          `json:"mk,omitempty"`
	Sigils   []dumpSigil     `json:"sg,omitempty"`
	FirstCls uint8           `json:"fc,omitempty"`
	NameCls  uint8           `json:"nc,omitempty"`
}

type dumpLangDef struct {
	ID      int    `json:"id"`
	Name    string `json:"n"`
	Aliases string `json:"a,omitempty"`
	Scan    uint8  `json:"s,omitempty"`
	Nested  uint8  `json:"ns,omitempty"`
	Code    int    `json:"c,omitempty"`
	Shell   uint8  `json:"sh,omitempty"`
	Conf    uint8  `json:"cf,omitempty"`
	Embed   uint8  `json:"em,omitempty"`
	Tmpl    uint8  `json:"tm,omitempty"`
	Exts    string `json:"e,omitempty"`
	Files   string `json:"f,omitempty"`
}

type dumpBundle struct {
	Langs []dumpLangDef  `json:"langs"`
	Specs []dumpCodeSpec `json:"specs"`
	Extra [3]int         `json:"extra"`
}

type encoder struct {
	buf bytes.Buffer
	tmp [binary.MaxVarintLen64]byte
}

func (e *encoder) uvarint(v uint64) {
	n := binary.PutUvarint(e.tmp[:], v)
	e.buf.Write(e.tmp[:n])
}

func (e *encoder) byte(b byte) {
	e.buf.WriteByte(b)
}

func (e *encoder) str(s string) {
	e.uvarint(uint64(len(s)))
	e.buf.WriteString(s)
}

func (e *encoder) strs(ss []string) {
	e.uvarint(uint64(len(ss)))
	for _, s := range ss {
		e.str(s)
	}
}

func main() {
	raw, err := os.ReadFile("langs_data.json")
	if err != nil {
		panic(err)
	}
	var b dumpBundle
	if err := json.Unmarshal(raw, &b); err != nil {
		panic(err)
	}
	var e encoder
	e.uvarint(uint64(len(b.Langs)))
	e.uvarint(uint64(len(b.Specs)))
	for _, x := range b.Extra {
		e.uvarint(uint64(x))
	}
	for _, sp := range b.Specs {
		e.uvarint(sp.Flags)
		e.strs(sp.Line)
		e.strs(sp.Docs)
		e.byte(sp.LineCls)
		e.uvarint(uint64(len(sp.Block)))
		for _, bl := range sp.Block {
			e.str(bl.Open)
			e.str(bl.Close)
			if bl.Nest {
				e.byte(1)
			} else {
				e.byte(0)
			}
			e.byte(bl.Cls)
		}
		e.uvarint(uint64(len(sp.Strs)))
		for _, st := range sp.Strs {
			e.str(st.Open)
			e.str(st.Close)
			e.byte(st.Cls)
			e.byte(st.Flags)
		}
		e.str(sp.Prefixes)
		e.uvarint(uint64(len(sp.Kw)))
		for _, kw := range sp.Kw {
			e.byte(kw.Cls)
			e.str(kw.Words)
			e.byte(kw.Role)
		}
		if sp.CI {
			e.byte(1)
		} else {
			e.byte(0)
		}
		e.str(sp.Extra)
		e.str(sp.StartX)
		e.str(sp.Ops)
		e.str(sp.Punct)
		e.str(sp.LineStr)
		e.str(sp.MemberKw)
		e.uvarint(uint64(len(sp.Sigils)))
		for _, sg := range sp.Sigils {
			e.byte(sg.B)
			e.byte(sg.Cls)
			var fl byte
			if sg.First {
				fl |= 1
			}
			if sg.Loose {
				fl |= 2
			}
			e.byte(fl)
		}
		e.byte(sp.FirstCls)
		e.byte(sp.NameCls)
	}
	for i, l := range b.Langs {
		if l.ID != i {
			panic(fmt.Sprintf("lang index mismatch: %d != %d", l.ID, i))
		}
		e.str(l.Name)
		e.str(l.Aliases)
		e.str(l.Exts)
		e.str(l.Files)
		e.byte(l.Scan)
		e.byte(l.Nested)
		e.byte(l.Shell)
		e.byte(l.Conf)
		e.byte(l.Embed)
		e.byte(l.Tmpl)
		e.uvarint(uint64(l.Code))
	}

	var gz bytes.Buffer
	w, err := gzip.NewWriterLevel(&gz, gzip.BestCompression)
	if err != nil {
		panic(err)
	}
	if _, err := w.Write(e.buf.Bytes()); err != nil {
		panic(err)
	}
	if err := w.Close(); err != nil {
		panic(err)
	}
	if err := os.WriteFile("langs.bin.gz", gz.Bytes(), 0o644); err != nil {
		panic(err)
	}
	fmt.Printf("wrote langs.bin.gz: %d raw -> %d gz bytes\n", e.buf.Len(), gz.Len())
}
