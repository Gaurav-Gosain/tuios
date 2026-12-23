package tmlapp

import (
	"bytes"
	_ "embed"
	"os"
	"path/filepath"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

//go:embed main.go.tmpl
var mainGo []byte

//go:embed run.go
var runGo []byte

//go:embed go.mod.tmpl
var mod []byte

//go:embed go.sum.tmpl
var sum []byte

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
	// Share the runner's command policy and CLI with the generated module.
	_, body, _ := bytes.Cut(runGo, []byte("package tmlapp\n"))
	for _, file := range []struct {
		name string
		data []byte
	}{
		{"main.go", mainGo},
		{"run.go", append([]byte("package main\n"), body...)},
		{"go.mod", mod},
		{"go.sum", sum},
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
