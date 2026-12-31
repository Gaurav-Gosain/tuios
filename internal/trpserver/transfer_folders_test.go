package trpserver

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/trptoken"
)

func TestTokenFolderLimits(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	store := &trptoken.Store{Path: filepath.Join(t.TempDir(), "tokens")}
	_, rec, err := store.Create(trptoken.Spec{Streams: []string{trptoken.StreamTransfer}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	cs := &clientSession{s: &Server{tokens: store}, token: &tokenScope{id: rec.ID}}
	check := func(path, want string) {
		t.Helper()
		dir, got, err := cs.tokenFolder(path, "file")
		if dir != nil {
			defer func() { _ = dir.Close() }()
		}
		if want == "" {
			if err == nil {
				t.Errorf("accepted %q as %q", path, got)
			}
			return
		}
		if err != nil || got != filepath.Join(home, want) {
			t.Fatalf("%q: got %q, %v", path, got, err)
		}
	}
	check("", "Downloads/tuios/file")
	check("~/Downloads/", "")
	check("~/Downloads/tuios/../outside", "")
	if _, err := store.SetFolders(rec.ID, []string{"~/project"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	check("", "project/file")
	check("~/Downloads/tuios/", "")
	if err := os.Symlink(home, filepath.Join(home, "project", "alias")); err != nil {
		t.Fatal(err)
	}
	check("~/project/alias/", "")
	if _, err := store.Revoke(rec.ID); err != nil {
		t.Fatal(err)
	}
	check("", "")
}

func TestTokenFolderSelection(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	store := &trptoken.Store{Path: filepath.Join(t.TempDir(), "tokens")}
	_, rec, err := store.Create(trptoken.Spec{Streams: []string{trptoken.StreamTransfer}, FilesRoots: []string{"~/work", "~/share"}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	cs := &clientSession{s: &Server{tokens: store}, token: &tokenScope{id: rec.ID}}
	for _, folder := range []string{"work", "share"} {
		dir := filepath.Join(home, folder)
		root, path, err := cs.tokenFolder(dir+"/", "report")
		if err != nil {
			t.Fatal(err)
		}
		if err := root.WriteFile("report", []byte(folder), 0600); err != nil {
			t.Fatal(err)
		}
		_ = root.Close()
		read, got, err := cs.tokenFolder(path, "")
		if err != nil {
			t.Fatal(err)
		}
		b, err := read.ReadFile(filepath.Base(got))
		_ = read.Close()
		if got != filepath.Join(dir, "report") || err != nil || string(b) != folder {
			t.Fatalf("%q: got %q, %v", got, b, err)
		}
	}
	if _, err := store.SetFolders(rec.ID, []string{"~/share"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	list, err := store.List(time.Now())
	if err != nil || len(list) != 1 || len(list[0].FilesRoots) != 1 || list[0].FilesRoots[0] != "~/share" {
		t.Fatalf("unexpected folders: %v", err)
	}
	for _, name := range []string{"", "other"} {
		dir, _, err := cs.tokenFolder("~/work/report", name)
		if dir != nil {
			_ = dir.Close()
		}
		if err == nil {
			t.Error("the old folder is still selected")
		}
	}
}
