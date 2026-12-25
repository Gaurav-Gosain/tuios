package theme

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/binary"
	"io"

	tint "github.com/lrstanley/bubbletint/v2"
)

const builtinTintSlots = 20

//go:generate go run ./gen_tints.go

//go:embed tints.bin.gz
var builtinTintsArchive []byte

func readZStr(b []byte) (string, []byte) {
	i := bytes.IndexByte(b, 0)
	if i < 0 {
		return string(b), nil
	}
	return string(b[:i]), b[i+1:]
}

func builtinTints() (def *tint.Tint, all []*tint.Tint) {
	zr, err := gzip.NewReader(bytes.NewReader(builtinTintsArchive))
	if err != nil {
		panic("theme: open tints archive: " + err.Error())
	}
	defer zr.Close()
	raw, err := io.ReadAll(zr)
	if err != nil {
		panic("theme: read tints archive: " + err.Error())
	}
	defID, rest := readZStr(raw)
	n := int(binary.BigEndian.Uint16(rest[:2]))
	rest = rest[2:]
	all = make([]*tint.Tint, n)
	for i := range n {
		flags := rest[0]
		rest = rest[1:]
		var display, id string
		display, rest = readZStr(rest)
		id, rest = readZStr(rest)
		t := &tint.Tint{DisplayName: display, ID: id, Dark: flags&1 != 0}
		nc := int(rest[0])
		rest = rest[1:]
		if flags&2 != 0 {
			t.CreditSources = make([]*tint.CreditSource, nc)
		}
		for k := range nc {
			var name, link string
			name, rest = readZStr(rest)
			link, rest = readZStr(rest)
			t.CreditSources[k] = &tint.CreditSource{Name: name, Link: link}
		}
		all[i] = t
		if t.ID == defID {
			def = t
		}
	}
	for i, t := range all {
		slots := [builtinTintSlots]**tint.Color{
			&t.Fg, &t.Bg, &t.SelectionBg, &t.Cursor,
			&t.BrightBlack, &t.BrightBlue, &t.BrightCyan, &t.BrightGreen,
			&t.BrightPurple, &t.BrightRed, &t.BrightWhite, &t.BrightYellow,
			&t.Black, &t.Blue, &t.Cyan, &t.Green,
			&t.Purple, &t.Red, &t.White, &t.Yellow,
		}
		data := rest[i*builtinTintSlots*4:]
		for j, slot := range slots {
			c := data[j*4 : j*4+4]
			if c[0] == 0 {
				continue
			}
			*slot = &tint.Color{R: c[1], G: c[2], B: c[3], A: 255}
		}
	}
	return def, all
}

func newBuiltinRegistry() {
	def, all := builtinTints()
	tint.DefaultRegistry = tint.NewRegistry(def, all...)
}
