package term

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/transfer"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/internal/pastequote"
)

var pasteDir = func() string { return filepath.Join(os.TempDir(), "guios-paste") }

const pasteKeep = 7 * 24 * time.Hour

var pasteImageTypes = map[transfer.Format]string{
	transfer.PNG: ".png",
	"image/jpeg": ".jpg",
	"image/gif":  ".gif",
	"image/webp": ".webp",
}

func (p *Pane) dialect() pastequote.Dialect {
	if p.hooks != nil && p.hooks.Dialect != nil {
		return p.hooks.Dialect(p.ID)
	}
	return pastequote.DialectFor(runtime.GOOS, "")
}

// PasteImage pastes the clipboard's image, or its files, as paths, and
// reports whether the clipboard held one.
func (p *Pane) PasteImage() bool {
	if p.ctx == nil {
		return false
	}
	d := p.ctx.Clipboard().Data()
	if text, _ := d.Read(transfer.Text); len(text) > 0 && !slices.ContainsFunc(d.Formats(), func(f transfer.Format) bool {
		return strings.HasPrefix(string(f), "image/")
	}) {
		return false
	}
	return p.pasteImage(d)
}

func (p *Pane) rejectDrop(paths []string) bool {
	dialect := p.dialect()
	for _, path := range paths {
		if _, refusal := pastequote.Path(dialect, path); refusal != "" {
			p.notify(refusal)
			return true
		}
	}
	return false
}

func (p *Pane) pasteImage(d transfer.Data) bool {
	t := p.term.Peek()
	if t == nil {
		return false
	}
	if len(d.Formats()) == 0 {
		p.notify(locales.ToastPasteClipboardUnreadable())
		return true
	}
	if text, _ := d.Read(transfer.Text); len(text) > 0 {
		return false
	}
	if files, _ := d.Files(); len(files) > 0 {
		quoted := make([]string, len(files))
		for i, f := range files {
			text, refusal := pastequote.Path(p.dialect(), f)
			if refusal != "" {
				p.notify(refusal)
				return true
			}
			quoted[i] = text
		}
		t.Paste(strings.Join(quoted, " "))
		return true
	}
	f, ok := imageToPaste(d)
	if !ok {
		return false
	}
	ext, ok := pasteImageTypes[f]
	if !ok {
		p.notify(locales.ToastPasteImageUnsupported(strings.ToUpper(strings.TrimPrefix(string(f), "image/"))))
		return true
	}
	img, err := d.Read(f)
	if err == nil && len(img) == 0 {
		err = errors.New("the image is empty")
	}
	var path string
	if err == nil {
		path, err = savePastedImage(img, ext)
	}
	if err != nil {
		p.notify(pasteImageError(err, pasteDir()))
		return true
	}
	text, refusal := pastequote.Path(p.dialect(), path)
	if refusal != "" {
		p.notify(refusal)
		return true
	}
	t.Paste(text)
	return true
}

func imageToPaste(d transfer.Data) (transfer.Format, bool) {
	formats := d.Formats()
	if slices.Contains(formats, transfer.PNG) {
		return transfer.PNG, true
	}
	for _, f := range formats {
		if strings.HasPrefix(string(f), "image/") {
			return f, true
		}
	}
	return "", false
}

func pasteImageError(err error, dir string) string {
	switch {
	case errors.Is(err, fs.ErrPermission):
		return locales.ToastPasteImageDenied(dir)
	case errors.Is(err, syscall.ENOSPC):
		return locales.ToastPasteImageDiskFull()
	}
	return locales.ToastPasteImageFailed(err.Error())
}

func savePastedImage(img []byte, ext string) (string, error) {
	dir := pasteDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	prunePasted(dir, time.Now().Add(-pasteKeep))
	f, err := os.CreateTemp(dir, "paste-*"+ext)
	if err != nil {
		return "", err
	}
	_, err = f.Write(img)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

func prunePasted(dir string, before time.Time) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasPrefix(name, "paste-") || !isPasteExt(filepath.Ext(name)) {
			continue
		}
		if info, err := e.Info(); err == nil && info.ModTime().Before(before) {
			os.Remove(filepath.Join(dir, name))
		}
	}
}

func isPasteExt(ext string) bool {
	for _, e := range pasteImageTypes {
		if e == ext {
			return true
		}
	}
	return false
}
