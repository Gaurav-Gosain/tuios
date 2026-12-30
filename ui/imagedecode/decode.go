// Package imagedecode reads pictures using the color range of each format.
package imagedecode

import (
	"image"
	"io"

	_ "golang.org/x/image/webp"
)

// Decode works like image.Decode. VP8 uses limited-range YCbCr, while
// image.YCbCr assumes the full range used by JPEG.
func Decode(r io.Reader) (image.Image, string, error) {
	img, format, err := image.Decode(r)
	if err == nil && format == "webp" {
		img = webpColors(img)
	}
	return img, format, err
}

//nolint:gosec // Each color channel is clamped to 0 through 255.
func webpColors(img image.Image) image.Image {
	var y *image.YCbCr
	var alpha []uint8
	var stride int
	switch m := img.(type) {
	case *image.YCbCr:
		y = m
	case *image.NYCbCrA:
		y, alpha, stride = &m.YCbCr, m.A, m.AStride
	default:
		return img
	}
	b := y.Rect
	out := image.NewNRGBA(b)
	for row := range b.Dy() {
		line := out.Pix[row*out.Stride:]
		for col := range b.Dx() {
			yi, ci := y.YOffset(b.Min.X+col, b.Min.Y+row), y.COffset(b.Min.X+col, b.Min.Y+row)
			l := 76309*(int32(y.Y[yi])-16) + 1<<15
			u, v := int32(y.Cb[ci])-128, int32(y.Cr[ci])-128
			px := line[col*4 : col*4+4 : col*4+4]
			px[0] = uint8(min(max((l+104597*v)>>16, 0), 255))
			px[1] = uint8(min(max((l-25675*u-53279*v)>>16, 0), 255))
			px[2] = uint8(min(max((l+132201*u)>>16, 0), 255))
			px[3] = 0xff
			if alpha != nil {
				px[3] = alpha[row*stride+col]
			}
		}
	}
	return out
}
