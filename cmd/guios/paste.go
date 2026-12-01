package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/Gaurav-Gosain/mygo/transfer"

	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/guios/shell"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

const (
	maxUpload = 64 << 20
	maxFile   = 32 << 20
)

func (a *App) remotePaste(id string, d transfer.Data) bool {
	h := a.hostOf(id)
	if !h.remote() {
		return false
	}
	files, _ := d.Files()
	var image []byte
	if len(files) == 0 {
		if t, err := d.Read(transfer.Text); err == nil && len(t) > 0 {
			return false
		}
		if b, err := d.Read(transfer.PNG); err == nil && len(b) > 0 {
			image = b
		}
	}
	if len(files) == 0 && image == nil {
		return false
	}
	if h.cl == nil {
		a.toast(locales.HostNotConnected(h.name))
		return true
	}
	dialer := h.dialer()
	type upload struct {
		name, file string
		data       []byte
	}
	var ups []upload
	total := len(image)
	if len(image) > maxFile {
		a.toast(locales.PasteTooLarge(maxFile >> 20))
		return true
	}
	if image != nil {
		ups = append(ups, upload{name: "pasted-image.png", data: image})
	}
	for _, f := range files {
		st, err := os.Stat(f)
		if err != nil || st.IsDir() {
			a.toast(locales.PasteNotAFile(filepath.Base(f)))
			return true
		}
		total += int(st.Size())
		if total > maxUpload || st.Size() > maxFile {
			a.toast(locales.PasteTooLarge(maxFile >> 20))
			return true
		}
		ups = append(ups, upload{name: filepath.Base(f), file: f})
	}
	if total > 1<<20 {
		a.toast(locales.PasteUploading(h.name))
	}
	go func() {
		cl, err := client.ConnectVia(dialer)
		if err != nil {
			a.update(func() { a.toast(fmt.Sprintf("%s: %v", h.name, err)) })
			return
		}
		defer cl.Close()
		var paths []string
		for _, u := range ups {
			data := u.data
			if u.file != "" {
				b, err := os.ReadFile(u.file)
				if err != nil {
					a.update(func() { a.toast(err.Error()) })
					return
				}
				data = b
			}
			var r proto.PasteFile
			if err := cl.Call("paste.file", proto.PasteFileParams{Name: u.name, Data: data}, &r); err != nil {
				a.update(func() { a.toast(fmt.Sprintf("%s: %v", h.name, err)) })
				return
			}
			paths = append(paths, pastedPath(h, r.Path))
		}
		a.update(func() {
			if e := a.terms[id]; e != nil && e.term != nil {
				e.term.Paste(strings.Join(paths, " "))
			}
		})
	}()
	return true
}

func shellEscape(p string) string {
	var b strings.Builder
	for _, r := range p {
		safe := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("/._-+@%:,=", r) || r > 0x7f
		if !safe {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func pastedPath(h *host, p string) string {
	if !h.windows() {
		return shellEscape(p)
	}
	for _, r := range p {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune(`._-:\/`, r)) {
			return shell.PSQuote(p)
		}
	}
	return p
}

var pasteDir = func() string { return filepath.Join(os.TempDir(), "guios-paste") }

const pasteKeep = 7 * 24 * time.Hour

var pasteImageTypes = map[transfer.Format]string{
	transfer.PNG: ".png",
	"image/jpeg": ".jpg",
	"image/gif":  ".gif",
	"image/webp": ".webp",
}

func (a *App) pasteImage(id string, d transfer.Data) bool {
	t := a.termFor(id)
	if t == nil {
		return false
	}
	if len(d.Formats()) == 0 {
		a.toast(locales.ToastPasteClipboardUnreadable())
		return true
	}
	if text, _ := d.Read(transfer.Text); len(text) > 0 {
		return false
	}
	if files, _ := d.Files(); len(files) > 0 {
		quoted := make([]string, len(files))
		for i, f := range files {
			quoted[i] = quotePath(runtime.GOOS, a.paneShell(id), f)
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
		a.toast(locales.ToastPasteImageUnsupported(strings.ToUpper(strings.TrimPrefix(string(f), "image/"))))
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
		a.toast(pasteImageError(err, pasteDir()))
		return true
	}
	t.Paste(quotePath(runtime.GOOS, a.paneShell(id), path))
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

func (a *App) paneShell(id string) string {
	for i := range a.st.Sessions {
		if p := a.st.Sessions[i].PaneByID(id); p != nil {
			return p.Shell
		}
	}
	if s := a.session(id); s != nil {
		if p := s.FocusPane(); p != nil {
			return p.Shell
		}
	}
	return ""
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

func quotePath(goos, shell, path string) string {
	safe := "._-/"
	if goos == "windows" {
		safe += `:\`
	}
	if path != "" && !strings.ContainsFunc(path, func(r rune) bool {
		return !('a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9' || strings.ContainsRune(safe, r))
	}) {
		return path
	}
	name := strings.ToLower(shell[strings.LastIndexAny(shell, `/\`)+1:])
	name = strings.TrimSuffix(name, ".exe")
	posix := slices.Contains([]string{"sh", "bash", "zsh", "fish", "dash", "ksh", "mksh"}, name)
	switch {
	case name == "cmd" && goos == "windows":
		return `"` + path + `"`
	case name == "pwsh" || name == "powershell" || goos == "windows" && !posix:
		var b strings.Builder
		b.WriteByte('\'')
		for _, r := range path {
			b.WriteRune(r)
			if strings.ContainsRune("'‘’‚‛", r) {
				b.WriteRune(r)
			}
		}
		b.WriteByte('\'')
		return b.String()
	}
	return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
}
