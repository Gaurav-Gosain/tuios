package droid

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"cmp"
	"compress/gzip"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// fileKinds are the files of the folder kinds, one of each kind, in the order
// in which the walk opens them.
var fileKinds = []string{
	"README.md", "page.html", "main.go", "notes.txt", "noending", ".dotfile", "server.log", "big.txt", "table.csv", "table.tsv", "data.json",
	"book.ipynb", "photo.jpg", "shape.png", "moving.gif", "small.webp", "drawing.svg", "paper.pdf", "tone.wav", "font.ttf", "pack.zip", "pack.tar.gz", "raw.bin", "empty.txt",
}

// kinds writes one file of each kind into dir. Files of the repository come
// from the checkout that the test runs in.
func kinds(m *machine, dir string) {
	m.t.Helper()
	repo := func(name string) string {
		data, err := os.ReadFile(filepath.Join(cmp.Or(os.Getenv("TUIOS_REPO"), "../../../.."), name))
		if err != nil {
			m.t.Fatal(err)
		}
		return string(data)
	}
	made := func(name string, fn func(io.Writer) error) {
		m.t.Helper()
		var b bytes.Buffer
		if err := fn(&b); err != nil {
			m.t.Fatalf("make %s: %v", name, err)
		}
		m.write(path.Join(dir, name), b.String())
	}
	var log, big strings.Builder
	for i := range 4000 {
		fmt.Fprintf(&log, "2026-01-02T10:%02d:%02d INFO request %d took %d ms\n", i/60%60, i%60, i, i%97)
	}
	for i := range 60000 {
		fmt.Fprintf(&big, "line %d of a big file with some words in it\n", i)
	}
	for name, text := range map[string]string{
		"README.md":   repo("README.md"),
		"page.html":   "<!doctype html><title>Shop</title><style>body{font-family:sans-serif}</style><h1>Shop</h1><p>A page with <b>bold</b> words.</p><table><tr><td>one<td>two</table>",
		"main.go":     repo("cmd/tuios-mobile/devhost/main.go"),
		"notes.txt":   "First line.\nSecond line, which is much longer than the screen of a phone, so that it must wrap or scroll to the side to be read.\n",
		"noending":    "#!/bin/sh\necho no ending\n",
		".dotfile":    "color = blue\n",
		"empty.txt":   "",
		"server.log":  log.String(),
		"big.txt":     big.String(),
		"table.csv":   "name,price,left\nlamp,12.50,3\nchair,40,12\n\"desk, oak\",310,1\n",
		"table.tsv":   "name\tprice\nlamp\t12.50\nchair\t40\n",
		"data.json":   `{"name":"shop","open":true,"items":[{"id":1,"tags":["a","b"]},{"id":2,"tags":[]}],"owner":{"city":"Oslo"}}`,
		"book.ipynb":  `{"nbformat":4,"nbformat_minor":5,"metadata":{},"cells":[{"cell_type":"markdown","metadata":{},"source":["# Prices"]},{"cell_type":"code","execution_count":1,"metadata":{},"source":["print(1+1)"],"outputs":[{"output_type":"stream","name":"stdout","text":["2\n"]}]}]}`,
		"drawing.svg": `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 120 80"><rect width="120" height="80" fill="#246"/><circle cx="60" cy="40" r="28" fill="#fc6"/></svg>`,
		"font.ttf":    repo("cmd/tuios-mobile/phone/assets/fonts/Inter-400.ttf"),
		"raw.bin":     "\x00\x01\x02\xff\xfe" + strings.Repeat("\x00\x10", 300),
		"paper.pdf":   paper(),
	} {
		m.write(path.Join(dir, name), text)
	}
	webp, err := base64.StdEncoding.DecodeString("UklGRiQAAABXRUJQVlA4IBgAAAAwAQCdASoBAAEAAwA0JaQAA3AA/vuUAAA=")
	if err != nil {
		m.t.Fatal(err)
	}
	m.write(path.Join(dir, "small.webp"), string(webp))
	made("photo.jpg", func(w io.Writer) error { return jpeg.Encode(w, colors(1600, 1200, 0), nil) })
	made("shape.png", func(w io.Writer) error { return png.Encode(w, colors(640, 480, 60)) })
	made("moving.gif", func(w io.Writer) error {
		var g gif.GIF
		for i := range 6 {
			img := image.NewPaletted(image.Rect(0, 0, 200, 120), color.Palette{color.Black, color.RGBA{250, 180, 40, 255}})
			for y := 40; y < 80; y++ {
				for x := range 40 {
					img.SetColorIndex(i*30+x, y, 1)
				}
			}
			g.Image, g.Delay = append(g.Image, img), append(g.Delay, 20)
		}
		return gif.EncodeAll(w, &g)
	})
	made("tone.wav", func(w io.Writer) error {
		const rate = 8000
		data := make([]int16, rate*2)
		for i := range data {
			data[i] = int16(8000 * math.Sin(2*math.Pi*440*float64(i)/rate))
		}
		size := uint32(2 * len(data))
		for _, v := range []any{[]byte("RIFF"), 36 + size, []byte("WAVEfmt "), uint32(16), uint16(1), uint16(1), uint32(rate), uint32(2 * rate), uint16(2), uint16(16), []byte("data"), size, data} {
			if err := binary.Write(w, binary.LittleEndian, v); err != nil {
				return err
			}
		}
		return nil
	})
	made("pack.zip", func(w io.Writer) error {
		z := zip.NewWriter(w)
		for _, name := range []string{"a.txt", "sub/b.txt"} {
			f, err := z.Create(name)
			if err != nil {
				return err
			}
			if _, err := io.WriteString(f, "in a zip\n"); err != nil {
				return err
			}
		}
		return z.Close()
	})
	made("pack.tar.gz", func(w io.Writer) error {
		packed := gzip.NewWriter(w)
		t := tar.NewWriter(packed)
		if err := t.WriteHeader(&tar.Header{Name: "a.txt", Mode: 0o644, Size: 9}); err != nil {
			return err
		}
		if _, err := io.WriteString(t, "in a tar\n"); err != nil {
			return err
		}
		if err := t.Close(); err != nil {
			return err
		}
		return packed.Close()
	})
}

func colors(w, h int, shift uint8) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, color.RGBA{uint8(x * 255 / w), uint8(y * 255 / h), 120 + shift, 255})
		}
	}
	return img
}

// paper is a PDF of one page.
func paper() string {
	page := "BT /F1 36 Tf 72 700 Td (A page of paper) Tj ET"
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(page), page),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	}
	var b strings.Builder
	b.WriteString("%PDF-1.4\n")
	places := make([]int, len(objects))
	for i, o := range objects {
		places[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	table := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, at := range places {
		fmt.Fprintf(&b, "%010d 00000 n \n", at)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, table)
	return b.String()
}
