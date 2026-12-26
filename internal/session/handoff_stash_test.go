package session

import (
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestAnUpgradeKeepsTheStash: the files that agents put in the stash stay on
// disk over an upgrade, and the new daemon knows them again: an agent opens
// its file, the same bytes are not stored twice, and the oldest file is still
// the first to go. What a put that was cut off left behind is removed.
func TestAnUpgradeKeepsTheStash(t *testing.T) {
	before, base := newStore(t)
	var paths []string
	for i, name := range []string{"plan.md", "shot.png"} {
		src := filepath.Join(base, name)
		writeBytes(t, src, 100, byte(10*i))
		res, err := before.put("s1", src, nil)
		if err != nil {
			t.Fatal(err)
		}
		paths = append(paths, res.Entry.Path)
		at := time.Now().Add(time.Duration(i-2) * time.Hour)
		if err := os.Chtimes(res.Entry.Path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	cut := filepath.Join(filepath.Dir(paths[0]), stashTempPrefix+"1")
	writeBytes(t, cut, 5, 1)

	after := newStashStore(before.socketPath)
	after.adoptFiles()
	f, entry, err := after.open("s1", paths[1])
	if err != nil {
		t.Fatalf("an agent cannot open its file after the upgrade: %v", err)
	}
	data, _ := io.ReadAll(f)
	_ = f.Close()
	if len(data) != 100 || entry.Kind != "image" {
		t.Errorf("the file has %d bytes and is a %s, want 100 bytes of an image", len(data), entry.Kind)
	}
	if after.owns("s2", paths[0]) {
		t.Error("another session owns the file")
	}
	got, err := after.list("s1", nil)
	if err != nil || got.Bytes != 200 || len(got.Entries) != 2 || got.Entries[0].Path != paths[0] {
		t.Errorf("the stash lists %+v, %v, want 200 bytes with the oldest file first", got, err)
	}
	if res, err := after.put("s1", filepath.Join(base, "plan.md"), nil); err != nil || !res.Deduped || res.Entries != 2 {
		t.Errorf("the same bytes gave %+v, %v, want the file that is there", res, err)
	}
	if _, err := os.Stat(cut); !os.IsNotExist(err) {
		t.Errorf("what a cut-off put left is still there: %v", err)
	}
}
