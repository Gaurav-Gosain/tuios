package main

import (
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/files"
)

// TestSharedFilesComeTogether: files that another app shares arrive one by one
// and show as one selection, also when they came before the app was ready, and a path into the app's own files is refused.
func TestSharedFilesComeTogether(t *testing.T) {
	synctest.Test(t, checkSharedFiles)
}

func checkSharedFiles(t *testing.T) {
	private, shared := t.TempDir(), t.TempDir()
	s, err := files.New(files.Options{Dir: filepath.Join(private, "files")})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	type result struct {
		got []files.Taken
		err error
	}
	shown := make(chan result, 4)
	in := &incoming{}
	next := func() result {
		select {
		case r := <-shown:
			return r
		case <-time.After(10 * time.Second):
			t.Fatal("nothing shows")
			return result{}
		}
	}
	write := func(p string) string {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	in.add(write(filepath.Join(shared, "a.txt")))
	in.add(write(filepath.Join(shared, "b.txt")))
	in.ready(fileDevice{Store: s, private: private}, func(got []files.Taken, err error) { shown <- result{got, err} }, nil)
	if r := next(); r.err != nil || len(r.got) != 2 || r.got[0].Name != "a.txt" || r.got[1].Size != 1 {
		t.Fatalf("two files: %+v", r)
	}
	key := write(filepath.Join(private, "id_ed25519"))
	link := filepath.Join(shared, "photo.jpg")
	if err := os.Symlink(key, link); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{key, link} {
		in.add(p)
		if r := next(); r.err == nil || len(r.got) != 0 {
			t.Fatalf("%s: %+v", p, r)
		}
	}
	if _, err := os.Stat(key); err != nil {
		t.Fatalf("the app's key is gone: %v", err)
	}
}
