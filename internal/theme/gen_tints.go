//go:build ignore

// gen_tints writes internal/theme/tints.bin.gz: bubbletint's built-in themes
// as a compressed binary table. Run it from the repository root after changing
// the bubbletint version in go.mod:
//
//	go run ./internal/theme/gen_tints.go
package main

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"fmt"
	"os"

	tint "github.com/lrstanley/bubbletint/v2"
)

func main() {
	all := tint.DefaultTints()
	def := tint.TintDraculaPlus

	var raw bytes.Buffer
	var colors bytes.Buffer
	raw.WriteString(def.ID)
	raw.WriteByte(0)
	_ = binary.Write(&raw, binary.BigEndian, uint16(len(all)))

	for _, t := range all {
		var flags byte
		if t.Dark {
			flags |= 1
		}
		if t.CreditSources != nil {
			flags |= 2
		}
		raw.WriteByte(flags)
		raw.WriteString(t.DisplayName)
		raw.WriteByte(0)
		raw.WriteString(t.ID)
		raw.WriteByte(0)
		if len(t.CreditSources) > 255 {
			panic(fmt.Sprintf("%s: too many credits (%d)", t.ID, len(t.CreditSources)))
		}
		raw.WriteByte(byte(len(t.CreditSources)))
		for _, c := range t.CreditSources {
			raw.WriteString(c.Name)
			raw.WriteByte(0)
			raw.WriteString(c.Link)
			raw.WriteByte(0)
		}
		for _, c := range tintSlots(t) {
			if c == nil {
				colors.Write([]byte{0, 0, 0, 0})
				continue
			}
			if c.A != 255 {
				panic(fmt.Sprintf("%s: a colour with alpha %d; the table stores opaque colours only", t.ID, c.A))
			}
			colors.Write([]byte{1, c.R, c.G, c.B})
		}
	}
	raw.Write(colors.Bytes())

	var gz bytes.Buffer
	zw, err := gzip.NewWriterLevel(&gz, gzip.BestCompression)
	if err != nil {
		panic(err)
	}
	if _, err := zw.Write(raw.Bytes()); err != nil {
		panic(err)
	}
	if err := zw.Close(); err != nil {
		panic(err)
	}
	if err := os.WriteFile("internal/theme/tints.bin.gz", gz.Bytes(), 0o644); err != nil {
		panic(err)
	}
	fmt.Printf("wrote %d tints: raw=%d B, gz=%d B\n", len(all), raw.Len(), gz.Len())
}

func tintSlots(t *tint.Tint) []*tint.Color {
	return []*tint.Color{
		t.Fg, t.Bg, t.SelectionBg, t.Cursor,
		t.BrightBlack, t.BrightBlue, t.BrightCyan, t.BrightGreen,
		t.BrightPurple, t.BrightRed, t.BrightWhite, t.BrightYellow,
		t.Black, t.Blue, t.Cyan, t.Green,
		t.Purple, t.Red, t.White, t.Yellow,
	}
}
