package tmlapp

import (
	"bytes"
	_ "embed"
	"os"
	"path/filepath"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/tarpack"
)

//go:generate go run ../tarpack/gen.go tmlapp.tar.bz2 go.mod.tmpl go.sum.tmpl main.go.tmpl run.go

//go:embed tmlapp.tar.bz2
var tmlappArchive []byte

// Export writes a standalone module. Never overwrite someone's own Go code.
func Export(dir string, src []byte) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(entries) > 0 {
		return errfmt.Errorf("%s contains files. Choose an empty directory", dir)
	}
	packed, err := tarpack.Unpack(tmlappArchive)
	if err != nil {
		return errfmt.Errorf("tmlapp archive: %w", err)
	}
	_, body, _ := bytes.Cut(packed["run.go"], []byte("package tmlapp\n"))
	for _, file := range []struct {
		name string
		data []byte
	}{
		{"main.go", packed["main.go.tmpl"]},
		{"run.go", append([]byte("package main\n"), body...)},
		{"go.mod", packed["go.mod.tmpl"]},
		{"go.sum", packed["go.sum.tmpl"]},
		{"design.tml", src},
	} {
		f, err := os.OpenFile(filepath.Join(dir, file.name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		_, err = f.Write(file.data)
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return err
		}
	}
	return nil
}
