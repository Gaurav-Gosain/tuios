// Package viewer uses the decoders and the viewers of a phone: ImageDecoder and
// PdfRenderer on Android, ImageIO, PDFKit and Quick Look on iOS.
package viewer

import (
	"context"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2"
)

const (
	pluginID = "tuiosviewer"
	workTime = 30 * time.Second
)

// Here reports whether this device has the viewer.
func Here() bool { return runtime.GOOS == "android" || runtime.GOOS == "ios" }

// Open shows a file in the viewer of the system, or in an app that the person
// chooses.
func Open(path string) error {
	ctx, stop := context.WithTimeout(context.Background(), workTime)
	defer stop()
	return mygo.Native(pluginID).Call(ctx, "open", map[string]any{"path": path}, nil)
}

// Picture reads a picture of a kind that the system knows, as HEIC and AVIF,
// maxPx along its longest side at most.
func Picture(data []byte, maxPx int) (image.Image, error) {
	m, _, err := draw("picture", data, map[string]any{"max_px": maxPx})
	return m, err
}

// PDF draws a page of a PDF, from 1, and returns how many pages it has.
func PDF(data []byte, page, maxPx int) (image.Image, int, error) {
	return draw("pdf", data, map[string]any{"page": page, "max_px": maxPx})
}

func draw(method string, data []byte, args map[string]any) (image.Image, int, error) {
	dir, err := os.MkdirTemp("", "tuios-view")
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	in, out := filepath.Join(dir, "in"), filepath.Join(dir, "out.png")
	if err := os.WriteFile(in, data, 0o600); err != nil {
		return nil, 0, err
	}
	args["path"], args["out"] = in, out
	ctx, stop := context.WithTimeout(context.Background(), workTime)
	defer stop()
	var got struct {
		Pages int `json:"pages"`
	}
	if err := mygo.Native(pluginID).Call(ctx, method, args, &got); err != nil {
		return nil, 0, err
	}
	f, err := os.Open(out)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = f.Close() }()
	m, err := png.Decode(f)
	return m, got.Pages, err
}
