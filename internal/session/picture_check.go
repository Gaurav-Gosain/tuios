package session

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"io"

	"tuios.dev/vt"
)

const (
	pngSignature     = "\x89PNG\r\n\x1a\n"
	maxPictureInside = 256 << 20
)

func isPicture(cmd *vt.KittyCommand, data []byte) bool {
	if cmd.Format == vt.KittyFormatPNG {
		if cmd.Compression == vt.KittyCompressionZlib {
			r, err := zlib.NewReader(bytes.NewReader(data))
			if err != nil {
				return false
			}
			if data, err = io.ReadAll(io.LimitReader(r, maxViewerPictures+1)); err != nil || len(data) > maxViewerPictures {
				return false
			}
		}
		return isPNG(data)
	}
	w, h, deep := int64(cmd.Width), int64(cmd.Height), int64(4)
	if cmd.Format == vt.KittyFormatRGB {
		deep = 3
	}
	if w <= 0 || h <= 0 || w > maxPictureInside || h > maxPictureInside/w/deep {
		return false
	}
	want := w * h * deep
	if cmd.Compression != vt.KittyCompressionZlib {
		return int64(len(data)) == want
	}
	return inflatesTo(bytes.NewReader(data), want)
}

func inflatesTo(r io.Reader, want int64) bool {
	z, err := zlib.NewReader(r)
	if err != nil {
		return false
	}
	n, err := io.Copy(io.Discard, io.LimitReader(z, want+1))
	return err == nil && n == want
}

func isPNG(data []byte) bool {
	rest, ok := bytes.CutPrefix(data, []byte(pngSignature))
	if !ok {
		return false
	}
	var pixels []io.Reader
	want := int64(0)
	for first := true; len(rest) >= 12; first = false {
		n := int64(binary.BigEndian.Uint32(rest))
		if n > int64(len(rest)-12) {
			return false
		}
		kind, body := string(rest[4:8]), rest[8:8+n]
		if crc32.ChecksumIEEE(rest[4:8+n]) != binary.BigEndian.Uint32(rest[8+n:]) || first != (kind == "IHDR") {
			return false
		}
		switch kind {
		case "IHDR":
			if want = pngBytes(body); want <= 0 {
				return false
			}
		case "IDAT":
			pixels = append(pixels, bytes.NewReader(body))
		case "IEND":
			return inflatesTo(io.MultiReader(pixels...), want)
		}
		rest = rest[12+n:]
	}
	return false
}

func pngBytes(head []byte) int64 {
	if len(head) != 13 {
		return 0
	}
	w, h := int64(binary.BigEndian.Uint32(head)), int64(binary.BigEndian.Uint32(head[4:]))
	channels := map[byte]int64{0: 1, 2: 3, 3: 1, 4: 2, 6: 4}[head[9]]
	bits := channels * int64(head[8])
	if w <= 0 || h <= 0 || bits <= 0 || head[8] > 16 || w > 1<<24 || h > 1<<24 {
		return 0
	}
	rows := func(w, h int64) int64 {
		if w <= 0 || h <= 0 {
			return 0
		}
		return h * (1 + (w*bits+7)/8)
	}
	total := int64(0)
	switch head[12] {
	case 0:
		total = rows(w, h)
	case 1:
		for _, p := range [7][4]int64{{0, 0, 8, 8}, {4, 0, 8, 8}, {0, 4, 4, 8}, {2, 0, 4, 4}, {0, 2, 2, 4}, {1, 0, 2, 2}, {0, 1, 1, 2}} {
			total += rows((w-p[0]+p[2]-1)/p[2], (h-p[1]+p[3]-1)/p[3])
		}
	}
	if total > maxPictureInside {
		return 0
	}
	return total
}
