package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/tmlpack"
)

func TestTestVersionMakesItsOwnRunner(t *testing.T) {
	root := t.TempDir()
	key := runtime.GOOS + "/" + runtime.GOARCH
	good := []byte(tmlpack.Marker + key + ".")
	builds := 0
	var broken error
	fresh := func() *appBuilder {
		return &appBuilder{
			runners: map[string][]byte{}, test: true, cache: filepath.Join(root, "dev-new"), beside: filepath.Join(root, "tml-runner"),
			fetch: func(context.Context, string, string) ([]byte, error) {
				t.Fatal("a test version downloads a runner")
				return nil, nil
			},
			compile: func(context.Context, string, string) ([]byte, error) { builds++; return good, broken },
		}
	}
	const says = "this is a test version of tuios. Install a release to make apps"
	broken = errors.New("no source")
	if _, err := fresh().runner(runtime.GOOS, runtime.GOARCH); err == nil || err.Error() != says {
		t.Fatalf("no source: %v", err)
	}
	none := fresh()
	none.compile = nil
	if _, err := none.runner(runtime.GOOS, runtime.GOARCH); err == nil || err.Error() != says || none.First("") {
		t.Fatalf("no way to build: %v", err)
	}

	broken, builds = nil, 0
	if err := os.MkdirAll(filepath.Join(root, "dev-old"), 0o700); err != nil {
		t.Fatal(err)
	}
	b := fresh()
	if !b.First("") {
		t.Fatal("the first build does not say that it is slow")
	}
	for range 2 {
		if _, err := b.runner(runtime.GOOS, runtime.GOARCH); err != nil || b.First("") {
			t.Fatalf("built: %v", err)
		}
		b = fresh()
	}
	if builds != 1 {
		t.Fatalf("%d builds, want 1 and then the kept one", builds)
	}
	if _, err := os.Stat(filepath.Join(root, "dev-old")); err == nil {
		t.Fatal("the runner of the old version is still there")
	}

	if err := os.RemoveAll(filepath.Join(root, "dev-new")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b.beside, good, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := fresh().runner(runtime.GOOS, runtime.GOARCH); err != nil || builds != 1 || fresh().First("") {
		t.Fatalf("beside tuios: %v, %d builds", err, builds)
	}
}
