package media

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"runtime"

	"github.com/Gaurav-Gosain/mygo/v2"
	"github.com/Gaurav-Gosain/mygo/v2/plugins/imagepicker"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const maxSide = 1600
const maxBytes = 960 << 10

func Dictate() (string, error) {
	var out struct{ Text string }
	err := mygo.Native("tuiosmedia").Call(context.Background(), "dictate", nil, &out)
	return out.Text, err
}

func Pick(limit int) ([][]byte, error) {
	paths, err := imagepicker.Pick(context.Background(), imagepicker.Options{Kind: imagepicker.Images, Limit: limit})
	defer func() {
		for _, path := range paths {
			_ = os.Remove(path)
		}
	}()
	if err != nil {
		return nil, err
	}
	if len(paths) > limit {
		return nil, errors.New("too many pictures")
	}
	seen := map[string]bool{}
	var images [][]byte
	for _, path := range paths {
		if seen[path] {
			return nil, errors.New("duplicate picture path")
		}
		seen[path] = true
		data, err := prepare(path)
		if err != nil {
			return nil, err
		}
		images = append(images, data)
	}
	return images, nil
}

func prepare(path string) ([]byte, error) {
	if runtime.GOOS == "android" || runtime.GOOS == "ios" {
		tmp, err := os.CreateTemp("", "picture-*.png")
		if err != nil {
			return nil, err
		}
		defer os.Remove(tmp.Name())
		if err = tmp.Close(); err != nil {
			return nil, err
		}
		var decoded bool
		err = mygo.Native("tuiosmedia").Call(context.Background(), "decode", map[string]any{"path": path, "output": tmp.Name(), "side": maxSide}, &decoded)
		if err != nil {
			return nil, err
		}
		if decoded {
			path = tmp.Name()
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 24000000/cfg.Height {
		return nil, errors.New("invalid picture size")
	}
	if _, err = f.Seek(0, 0); err != nil {
		return nil, err
	}
	img, kind, err := image.Decode(f)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	for side := maxSide; side >= 400; side /= 2 {
		if n := max(cfg.Width, cfg.Height); n > side {
			dst := image.NewRGBA(image.Rect(0, 0, max(1, cfg.Width*side/n), max(1, cfg.Height*side/n)))
			draw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Src, nil)
			img = dst
		}
		if kind == "png" {
			buf.Reset()
			if err = png.Encode(&buf, img); err != nil {
				return nil, err
			}
			if buf.Len() <= maxBytes {
				return buf.Bytes(), nil
			}
		}
		buf.Reset()
		if err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 87}); err != nil {
			return nil, err
		}
		if buf.Len() <= maxBytes {
			return buf.Bytes(), nil
		}
	}
	return nil, errors.New("picture too large")
}
