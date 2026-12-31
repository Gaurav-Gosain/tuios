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
	"tuios.dev/ui/imagedecode"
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

// Shoot shows the camera and prepares the picture that it takes. It gives
// nothing when the person goes back.
func Shoot() ([]byte, error) {
	path, err := imagepicker.Capture(context.Background())
	if err != nil || path == "" {
		return nil, err
	}
	defer os.Remove(path)
	return prepare(path)
}

// The kinds of Clip.
const (
	ClipPicture = "picture"
	ClipFile    = "file"
)

// Clip says what the clipboard holds: a picture, a file, or nothing that a
// message can take. It reads only the kinds, so the system asks nothing.
func Clip() string {
	var out struct{ Kind string }
	if err := mygo.Native("tuiosmedia").Call(context.Background(), "clip", nil, &out); err != nil {
		return ""
	}
	return out.Kind
}

// Paste copies what the clipboard holds into files of the app, and returns
// their paths.
func Paste() ([]string, error) {
	var out struct{ Paths []string }
	err := mygo.Native("tuiosmedia").Call(context.Background(), "paste", nil, &out)
	return out.Paths, err
}

// Pictures prepares the pictures at paths, and removes these files. It fails
// when one of them is not a picture.
func Pictures(paths []string) ([][]byte, error) {
	defer func() {
		for _, p := range paths {
			_ = os.Remove(p)
		}
	}()
	var out [][]byte
	for _, p := range paths {
		data, err := prepare(p)
		if err != nil {
			return nil, err
		}
		out = append(out, data)
	}
	return out, nil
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
	img, kind, err := imagedecode.Decode(f)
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

// ReadAnswer stops the current voice when text is empty.
func ReadAnswer(text string) error {
	method := "read"
	if text == "" {
		method = "stopReading"
	}
	return mygo.Native("tuiosmedia").Call(context.Background(), method, map[string]string{"text": text}, nil)
}
