package session

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"io"
	"time"

	"tuios.dev/vt"
)

const (
	pngSignature        = "\x89PNG\r\n\x1a\n"
	pngInfoBytes        = 29
	maxPictureInside    = 128 << 20
	pictureInflateBurst = 256 << 20
	pictureInflateRate  = 256 << 20
)

type rateBudget struct {
	left float64
	at   time.Time
}

func (b *rateBudget) spend(n int64, rate, burst float64) bool {
	now := time.Now()
	if b.at.IsZero() {
		b.left = burst
	} else {
		b.left = min(b.left+now.Sub(b.at).Seconds()*rate, burst)
	}
	b.at = now
	if float64(n) > b.left {
		return false
	}
	b.left -= float64(n)
	return true
}

func rawBytes(cmd *vt.KittyCommand) int64 {
	w, h, deep := int64(cmd.Width), int64(cmd.Height), int64(4)
	if cmd.Format == vt.KittyFormatRGB {
		deep = 3
	}
	switch {
	case w <= 0 || h <= 0:
		return 0
	case w > maxPictureInside || h > maxPictureInside/w/deep:
		return maxPictureInside + 1
	}
	return w * h * deep
}

func pngInfo(head []byte) []byte {
	if len(head) < pngInfoBytes || string(head[:8]) != pngSignature || string(head[12:16]) != "IHDR" {
		return nil
	}
	return head[16:pngInfoBytes]
}

func insideOf(cmd *vt.KittyCommand, head []byte) int64 {
	packed := cmd.Compression == vt.KittyCompressionZlib
	switch {
	case cmd.Format != vt.KittyFormatPNG && packed:
		return rawBytes(cmd)
	case cmd.Format != vt.KittyFormatPNG:
		return 0
	case packed:
		return maxPictureInside
	}
	return pngBytes(pngInfo(head))
}

func pictureIn(cmd *vt.KittyCommand, data []byte) []byte {
	packed := cmd.Compression == vt.KittyCompressionZlib
	if cmd.Format == vt.KittyFormatPNG {
		if !packed {
			return pngIn(data)
		}
		rest := bytes.NewReader(data)
		z, err := zlib.NewReader(rest)
		if err != nil {
			return nil
		}
		inner, err := io.ReadAll(io.LimitReader(z, maxViewerPictures+1))
		if err != nil || len(inner) > maxViewerPictures || len(inner) == 0 || len(pngIn(inner)) != len(inner) {
			return nil
		}
		return data[:len(data)-rest.Len()]
	}
	want := rawBytes(cmd)
	switch {
	case want <= 0 || want > maxPictureInside:
		return nil
	case packed:
		rest := bytes.NewReader(data)
		if !inflatesTo(rest, want) {
			return nil
		}
		return data[:len(data)-rest.Len()]
	case int64(len(data)) < want || int64(len(data)) > want && cmd.Medium == vt.KittyMediumFile:
		return nil
	}
	return data[:want]
}

func inflatesTo(r io.Reader, want int64) bool {
	z, err := zlib.NewReader(r)
	if err != nil {
		return false
	}
	n, err := io.Copy(io.Discard, io.LimitReader(z, want+1))
	return err == nil && n == want
}

func pngIn(data []byte) []byte {
	rest, ok := bytes.CutPrefix(data, []byte(pngSignature))
	if !ok {
		return nil
	}
	var pixels []io.Reader
	want := int64(0)
	for first := true; len(rest) >= 12; first = false {
		n := int64(binary.BigEndian.Uint32(rest))
		if n > int64(len(rest)-12) {
			return nil
		}
		kind, body := string(rest[4:8]), rest[8:8+n]
		if crc32.ChecksumIEEE(rest[4:8+n]) != binary.BigEndian.Uint32(rest[8+n:]) || first != (kind == "IHDR") {
			return nil
		}
		switch kind {
		case "IHDR":
			if want = pngBytes(body); want <= 0 || want > maxPictureInside {
				return nil
			}
		case "IDAT":
			pixels = append(pixels, bytes.NewReader(body))
		case "IEND":
			if !inflatesTo(io.MultiReader(pixels...), want) {
				return nil
			}
			return data[:len(data)-len(rest)+12+int(n)]
		}
		rest = rest[12+n:]
	}
	return nil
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
	return total
}
