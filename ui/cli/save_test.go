package cli

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"tuios.dev/ui/cli/editor"
)

func fixes(t *testing.T, err error, words string) []editor.Fix {
	t.Helper()
	var s *editor.SaveError
	if !errors.As(err, &s) || !strings.Contains(s.Words, words) || strings.Contains(s.Words, "/") || len(s.Fixes) == 0 {
		t.Fatalf("%v, want %q and a way out", err, words)
	}
	return s.Fixes
}

func TestSaveKeepsBothVersions(t *testing.T) {
	dir := t.TempDir()
	a := &appFile{path: put(t, filepath.Join(dir, "shop.tml"), "one", 0o600)}
	if _, err := a.open(); err != nil {
		t.Fatal(err)
	}
	put(t, a.path, "other", 0o600)
	ways := fixes(t, a.save("Shop", []byte("mine")), "Another program changed this file")
	if _, said, err := ways[0].Do("Shop", []byte("mine")); err != nil || !strings.Contains(said, "shop-other.tml") {
		t.Fatal(said, err)
	}
	mine, _ := os.ReadFile(a.path)
	other, _ := os.ReadFile(filepath.Join(dir, "shop-other.tml"))
	if string(mine) != "mine" || string(other) != "other" {
		t.Fatalf("%q, %q", mine, other)
	}
	const third = `<tml version="1"><text>third</text></tml>`
	put(t, a.path, third, 0o600)
	ways = fixes(t, a.save("Shop", []byte("mine")), "Another program")
	if open, _, err := ways[1].Do("Shop", []byte("mine")); err != nil || string(open) != third {
		t.Fatal(string(open), err)
	}
	if err := a.save("Shop", []byte("next")); err != nil {
		t.Fatal(err)
	}
}

func TestSaveSomewhereElse(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a folder that refuses files")
	}
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	a := &appFile{path: put(t, filepath.Join(dir, "shop.tml"), "one", 0o600)}
	if _, err := a.open(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil { // #nosec G302 -- a folder of the test.
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(dir, 0o700) }() // #nosec G302 -- a folder of the test.
	ways := fixes(t, a.save("Shop", []byte("mine")), "This folder is read-only")
	if ways[0].Name != "Save in Home" {
		t.Fatal(ways[0].Name)
	}
	if _, said, err := ways[0].Do("Shop", []byte("mine")); err != nil || !strings.Contains(said, "~/shop.tml") {
		t.Fatal(said, err)
	}
	if err := a.save("Shop", []byte("next")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(home, "shop.tml")); string(b) != "next" {
		t.Fatalf("%q", b)
	}
	left, _ := filepath.Glob(filepath.Join(home, ".*"))
	if len(left) > 0 {
		t.Fatal(left)
	}
}

func TestTwoEditorsLoseNothing(t *testing.T) {
	path := put(t, filepath.Join(t.TempDir(), "shop.tml"), "one", 0o600)
	var wg sync.WaitGroup
	won, open := make([]error, 8), make([]appFile, 8)
	for i := range open {
		open[i].path = path
		if _, err := open[i].open(); err != nil {
			t.Fatal(err)
		}
	}
	for i := range open {
		wg.Go(func() { won[i] = open[i].save("Shop", []byte(strings.Repeat("x", i+4))) })
	}
	wg.Wait()
	n := 0
	for _, err := range won {
		if err == nil {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d editors saved over each other", n)
	}
}

func TestInvalidOtherKeepsConflict(t *testing.T) {
	a := &appFile{path: put(t, filepath.Join(t.TempDir(), "shop.tml"), todoApp, 0o600)}
	if _, err := a.open(); err != nil {
		t.Fatal(err)
	}
	put(t, a.path, "<tml", 0o600)
	mine := []byte(strings.Replace(todoApp, "Day", "Week", 1))
	ways := fixes(t, a.save("Week", mine), "Another program")
	if _, _, err := ways[1].Do("Week", mine); err == nil {
		t.Fatal("Toffee accepted an incomplete file")
	}
	fixes(t, a.save("Week", mine), "Another program")
	if got, err := os.ReadFile(a.path); err != nil || string(got) != "<tml" {
		t.Fatalf("external file = %q, %v", got, err)
	}
}
