package tmlapp

import (
	"bytes"
	"os"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/tarpack"
)

func TestArchiveMatchesFiles(t *testing.T) {
	packed, err := tarpack.Unpack(tmlappArchive)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{"go.mod.tmpl", "go.sum.tmpl", "main.go.tmpl", "run.go"}
	if len(packed) != len(names) {
		t.Fatalf("archive holds %d files, want %d", len(packed), len(names))
	}
	for _, name := range names {
		want, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(packed[name], want) {
			t.Errorf("%s differs from archive; run go generate ./internal/tmlapp", name)
		}
	}
}
