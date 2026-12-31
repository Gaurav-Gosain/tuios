//go:build ignore

// Package the guios artwork for 1x and 2x Mac displays.
package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"log"
	"os"

	"golang.org/x/image/draw"
)

func main() {
	f, err := os.Open("cmd/guios/resources/icon.png")
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	src, err := png.Decode(f)
	if err != nil {
		log.Fatal(err)
	}
	var body bytes.Buffer
	for _, part := range []struct {
		kind string
		size int
	}{
		{"is32", 16}, {"ic11", 32}, {"il32", 32}, {"ic12", 64},
		{"ic07", 128}, {"ic13", 256}, {"ic08", 256}, {"ic14", 512}, {"ic09", 512}, {"ic10", 1024},
	} {
		im := image.NewNRGBA(image.Rect(0, 0, part.size, part.size))
		draw.CatmullRom.Scale(im, im.Bounds(), src, src.Bounds(), draw.Src, nil)
		if part.kind == "is32" || part.kind == "il32" {
			smallIcon(&body, part.kind, im.Pix)
			continue
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, im); err != nil {
			log.Fatal(err)
		}
		chunk(&body, part.kind, buf.Bytes())
	}
	var icon bytes.Buffer
	chunk(&icon, "icns", body.Bytes())
	if err := os.WriteFile(os.Args[1], icon.Bytes(), 0o644); err != nil {
		log.Fatal(err)
	}
}

func chunk(b *bytes.Buffer, kind string, data []byte) {
	b.WriteString(kind)
	b.Write(binary.BigEndian.AppendUint32(nil, uint32(len(data)+8)))
	b.Write(data)
}

func smallIcon(body *bytes.Buffer, kind string, pix []byte) {
	var rgb, mask bytes.Buffer
	for ch := 0; ch < 3; ch++ {
		for i := 0; i < len(pix); i += 4 {
			if i%(128*4) == 0 {
				rgb.WriteByte(127)
			}
			rgb.WriteByte(pix[i+ch])
		}
	}
	for i := 3; i < len(pix); i += 4 {
		mask.WriteByte(pix[i])
	}
	chunk(body, kind, rgb.Bytes())
	chunk(body, kind[1:2]+"8mk", mask.Bytes())
}
