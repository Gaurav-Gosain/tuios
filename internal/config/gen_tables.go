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

type dumpAction struct {
	Name        string   `json:"n"`
	Desc        string   `json:"d,omitempty"`
	Count       uint8    `json:"c,omitempty"`
	Run         uint8    `json:"r,omitempty"`
	Hidden      bool     `json:"h,omitempty"`
	Aliases     []string `json:"a,omitempty"`
	GUI         bool     `json:"g,omitempty"`
	Repeat      bool     `json:"p,omitempty"`
	MobileLabel string   `json:"ml,omitempty"`
	MobileOrder uint8    `json:"mo,omitempty"`
}

type dumpFileKey struct {
	Path        string   `json:"p"`
	Type        string   `json:"t,omitempty"`
	Section     string   `json:"s,omitempty"`
	Description string   `json:"d,omitempty"`
	Default     string   `json:"df,omitempty"`
	Accepted    []string `json:"a,omitempty"`
	FileOnly    string   `json:"fo,omitempty"`
	DockLook    bool     `json:"dl,omitempty"`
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

func writeGZ(path string, raw []byte) int {
	var gz bytes.Buffer
	w, err := gzip.NewWriterLevel(&gz, gzip.BestCompression)
	if err != nil {
		panic(err)
	}
	if _, err := w.Write(raw); err != nil {
		panic(err)
	}
	if err := w.Close(); err != nil {
		panic(err)
	}
	if err := os.WriteFile(path, gz.Bytes(), 0o644); err != nil {
		panic(err)
	}
	return gz.Len()
}

func genActions() {
	raw, err := os.ReadFile("actions_data.json")
	if err != nil {
		panic(err)
	}
	var acts []dumpAction
	if err := json.Unmarshal(raw, &acts); err != nil {
		panic(err)
	}
	var e encoder
	e.uvarint(uint64(len(acts)))
	for _, a := range acts {
		e.str(a.Name)
		e.str(a.Desc)
		e.byte(a.Count)
		var flags byte = a.Run & 0x3
		if a.Hidden {
			flags |= 1 << 2
		}
		if a.GUI {
			flags |= 1 << 3
		}
		if a.Repeat {
			flags |= 1 << 4
		}
		if a.MobileOrder > 0 {
			flags |= 1 << 5
		}
		if len(a.Aliases) > 0 {
			flags |= 1 << 6
		}
		e.byte(flags)
		if len(a.Aliases) > 0 {
			e.strs(a.Aliases)
		}
		if a.MobileOrder > 0 {
			e.str(a.MobileLabel)
			e.byte(a.MobileOrder)
		}
	}
	gzLen := writeGZ("actions.bin.gz", e.buf.Bytes())
	fmt.Printf("wrote actions.bin.gz: %d raw -> %d gz bytes (%d entries)\n", e.buf.Len(), gzLen, len(acts))
}

func genFileKeys() {
	raw, err := os.ReadFile("file_keys_data.json")
	if err != nil {
		panic(err)
	}
	var keys []dumpFileKey
	if err := json.Unmarshal(raw, &keys); err != nil {
		panic(err)
	}
	var e encoder
	e.uvarint(uint64(len(keys)))
	for _, k := range keys {
		if k.DockLook {
			e.byte(1)
			e.str(k.Path)
			continue
		}
		e.byte(0)
		e.str(k.Path)
		e.str(k.Type)
		e.str(k.Section)
		e.str(k.Description)
		e.str(k.Default)
		e.strs(k.Accepted)
		e.str(k.FileOnly)
	}
	gzLen := writeGZ("file_keys.bin.gz", e.buf.Bytes())
	fmt.Printf("wrote file_keys.bin.gz: %d raw -> %d gz bytes (%d entries)\n", e.buf.Len(), gzLen, len(keys))
}

func main() {
	genActions()
	genFileKeys()
}
