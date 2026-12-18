package main

import (
	"go/format"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestEveryKindWritesItsFiles(t *testing.T) {
	for kind, files := range map[string][]string{
		"app":    {"go.mod", "main.go", "README.md"},
		"tml":    {"app.tml", "README.md"},
		"script": {"run.sh"},
	} {
		dir := filepath.Join(t.TempDir(), "my-"+kind)
		if code := run([]string{"--kind", kind, "--no-tidy", dir}, io.Discard, io.Discard); code != 0 {
			t.Fatalf("%s: exit %d", kind, code)
		}
		for _, f := range files {
			if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
				t.Errorf("%s: %v", kind, err)
			}
		}
	}
}

func TestAppSourceIsFormattedGo(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "demo")
	if code := run([]string{"--no-tidy", dir}, io.Discard, io.Discard); code != 0 {
		t.Fatalf("exit %d", code)
	}
	src, err := os.ReadFile(filepath.Join(dir, "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := format.Source(src)
	if err != nil {
		t.Fatalf("main.go does not parse: %v", err)
	}
	if string(got) != string(src) {
		t.Error("main.go is not gofmt formatted")
	}
}

func TestRefusesABadNameAndAnExistingFolder(t *testing.T) {
	if code := run([]string{"Bad!"}, io.Discard, io.Discard); code != 2 {
		t.Errorf("a bad name gave exit %d, want 2", code)
	}
	dir := filepath.Join(t.TempDir(), "taken")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if code := run([]string{"--no-tidy", dir}, io.Discard, io.Discard); code != 1 {
		t.Errorf("an existing folder gave exit %d, want 1", code)
	}
}
