package config

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"testing"
)

func TestWatcherRecognizesOnlyLatestSuccessfulSaveToSamePath(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.toml")
	other := filepath.Join(dir, "b.toml")
	seen := lastSelfWrite()
	a, b := []byte("x = 1\n"), []byte("x = 2\n")
	for _, data := range [][]byte{a, b} {
		if err := writeConfigBytes(data, p); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(p, a, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, b, 0600); err != nil {
		t.Fatal(err)
	}
	check := func(path string, data []byte, want bool) {
		t.Helper()
		after := map[string][sha256.Size]byte{path: sha256.Sum256(data)}
		if self, _ := onlySelfWrites(nil, after, seen); self != want {
			t.Errorf("%s content %q: self %t, want %t", filepath.Base(path), data, self, want)
		}
	}
	check(p, a, false)
	check(other, b, false)
	check(p, b, true)
	if err := writeConfigBytes(a, dir); err == nil {
		t.Fatal("save over directory succeeded")
	}
	check(dir, a, false)
}
