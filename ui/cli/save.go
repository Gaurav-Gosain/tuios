package cli

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"tuios.dev/tml/edit"
	"tuios.dev/ui/cli/editor"
)

var errChangedOutside = errors.New("another program changed the file")
var errFileBusy = errors.New("another save is in progress")

func (a *appFile) save(title string, src []byte) error {
	if err := a.write(title, src); err != nil {
		return a.wayOut(err, src)
	}
	return nil
}

func (a *appFile) wayOut(err error, src []byte) error {
	again := editor.Fix{Name: "Try again", Do: func(title string, src []byte) ([]byte, string, error) {
		return nil, "Saved.", a.save(title, src)
	}}
	words := "Your app cannot be saved here."
	switch {
	case errors.Is(err, errFileBusy):
		return &editor.SaveError{Words: "Another save is in progress. Try again.", Fixes: []editor.Fix{again}}
	case errors.Is(err, errChangedOutside):
		return &editor.SaveError{Words: "Another program changed this file.", Fixes: []editor.Fix{
			{Name: "Keep mine", Do: a.keepMine}, {Name: "Use the other", Do: a.useOther}}}
	case errors.Is(err, fs.ErrNotExist):
		words = "The file of your app is gone."
		if st, serr := os.Stat(filepath.Dir(wholePath(a.path))); serr == nil && st.IsDir() {
			return &editor.SaveError{Words: words, Fixes: []editor.Fix{{Name: "Save it again", Do: func(title string, src []byte) ([]byte, string, error) {
				a.last = nil
				return nil, "Saved.", a.save(title, src)
			}}}}
		}
	case errors.Is(err, fs.ErrPermission), errors.Is(err, syscall.EROFS):
		words = "This folder is read-only."
	case errors.Is(err, syscall.ENOSPC), errors.Is(err, syscall.EFBIG), errors.Is(err, syscall.EDQUOT):
		words = "The disk is full."
	}
	return &editor.SaveError{Words: words, Fixes: append(a.elsewhere(len(src)), again)}
}

func (a *appFile) elsewhere(size int) []editor.Fix {
	home, _ := os.UserHomeDir()
	var out []editor.Fix
	for _, to := range [][2]string{{"Documents", filepath.Join(home, "Documents")}, {"Home", home}, {"the temporary folder", os.TempDir()}} {
		if len(out) > 0 || to[1] == "" || to[1] == filepath.Dir(wholePath(a.path)) || !takes(to[1], size) {
			continue
		}
		out = append(out, editor.Fix{Name: "Save in " + to[0], Do: func(title string, src []byte) ([]byte, string, error) {
			base := fileName(title)
			if a.path != "" {
				base = strings.TrimSuffix(filepath.Base(a.path), filepath.Ext(a.path))
			}
			next := &appFile{may: a.may}
			if err := next.create(filepath.Join(to[1], base), src); err != nil {
				return nil, "", a.wayOut(err, src)
			}
			*a = *next
			return nil, "Your app is now " + anywhere(a.path), nil
		}})
	}
	return out
}

func takes(dir string, size int) bool {
	f, err := os.CreateTemp(dir, ".tml-edit-*")
	if err != nil {
		return false
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, err = f.Write(make([]byte, size))
	return errors.Join(err, f.Close()) == nil
}

func (a *appFile) keepMine(title string, src []byte) ([]byte, string, error) {
	other, err := os.ReadFile(a.path)
	if err != nil {
		return nil, "", a.wayOut(err, src)
	}
	next := &appFile{}
	if err := next.create(strings.TrimSuffix(a.path, filepath.Ext(a.path))+"-other", other); err != nil {
		return nil, "", a.wayOut(err, src)
	}
	a.last = other
	return nil, "Kept yours. The other version is " + filepath.Base(next.path), a.save(title, src)
}

func (a *appFile) useOther(_ string, src []byte) ([]byte, string, error) {
	other, err := readTML(a.path, nil)
	if err != nil {
		return nil, "", a.wayOut(err, src)
	}
	if _, err := edit.Open(other); err != nil {
		return nil, "", &editor.SaveError{
			Words: "Toffee cannot open the other version. Fix the file or choose Keep mine.",
			Fixes: []editor.Fix{{Name: "Keep mine", Do: a.keepMine}, {Name: "Use the other", Do: a.useOther}},
		}
	}
	a.last = other
	a.may.own(isMine(a.path, other))
	return other, "This is the other version. Press Ctrl+Z to get yours back.", nil
}

const lockAge = 10 * time.Second

func locked(file string, do func() error) error {
	lock := filepath.Join(filepath.Dir(file), "."+filepath.Base(file)+".lock")
	for began := time.Now(); time.Since(began) < 2*time.Second; time.Sleep(10 * time.Millisecond) {
		f, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if errors.Is(err, fs.ErrExist) {
			if st, serr := os.Stat(lock); serr == nil && time.Since(st.ModTime()) > lockAge {
				_ = os.Remove(lock)
			}
			continue
		}
		if err != nil {
			return err
		}
		_ = f.Close()
		defer func() { _ = os.Remove(lock) }()
		return do()
	}
	return errFileBusy
}
