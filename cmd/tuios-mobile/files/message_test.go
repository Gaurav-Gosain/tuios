package files

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func ownStore(t *testing.T, dir string, keep int64) *Store {
	t.Helper()
	s, err := New(Options{Dir: dir, Call: func(_, verb string, _ map[string]any, out any) error {
		data, _ := json.Marshal(map[string]any{"dir": "/run/drop/1", "keep_bytes": keep})
		return json.Unmarshal(data, out)
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func taken(t *testing.T, s *Store, name, text string) Taken {
	t.Helper()
	from := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(from, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := s.Take(filepath.Join(t.TempDir(), "private"), from)
	if err != nil {
		t.Fatal(err)
	}
	return got[0]
}

// TestKeptFilesOutliveTheApp: a file of a message that waits is there after the
// app started again, and after an update gave the app another folder. A file that
// no message has goes.
func TestKeptFilesOutliveTheApp(t *testing.T) {
	base := t.TempDir()
	was := filepath.Join(base, "was")
	s := ownStore(t, was, 0)
	kept, err := s.Keep([]Taken{taken(t, s, "notes.txt", "hello"), taken(t, s, "other.txt", "")})
	if err != nil {
		t.Fatal(err)
	}
	lost, err := s.Keep([]Taken{taken(t, s, "lost.txt", "x")})
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	now := filepath.Join(base, "now")
	if err := os.Rename(was, now); err != nil {
		t.Fatal(err)
	}
	s = ownStore(t, now, 0)
	s.KeepOnly([]string{kept[0].Path, kept[1].Path})
	if data, err := os.ReadFile(s.Local(kept[0].Path)); err != nil || string(data) != "hello" {
		t.Fatalf("%q, %v", data, err)
	}
	if _, err := os.Stat(s.Local(lost[0].Path)); err == nil {
		t.Fatal("the file without a message is still there")
	}
	s.Drop(kept[:1])
	if _, err := os.Stat(s.Local(kept[0].Path)); err == nil {
		t.Fatal("the dropped file is still there")
	}
	if _, err := os.Stat(s.Local(kept[1].Path)); err != nil {
		t.Fatal("the other file left with it")
	}
}

// TestKeptNamesAreSafe: a name with signs of a path or of a second line stays one
// name in the folder of the app.
func TestKeptNamesAreSafe(t *testing.T) {
	s := ownStore(t, t.TempDir(), 0)
	for name, want := range map[string]string{
		"../../escape.txt": "escape.txt", "..": "file", "": "file", "a b & $(x) \"q\".txt": "a b & $(x) _q_.txt", "two\nlines\r.txt": "two_lines_.txt",
		"C:\\x\\y.txt": "C__x_y.txt", "Büro über 東京.pdf": "Büro über 東京.pdf",
	} {
		f := taken(t, s, "from", "x")
		f.Name = name
		got, err := s.Keep([]Taken{f})
		if err != nil {
			t.Fatalf("%q: %v", name, err)
		}
		if got[0].Name != want || filepath.Base(got[0].Path) != want || !within(filepath.Join(s.o.Dir, "kept"), s.Local(got[0].Path)) {
			t.Errorf("%q: %+v", name, got[0])
		}
	}
}

// TestDropLeavesOtherFiles: only files that the app copied leave with a chip.
func TestDropLeavesOtherFiles(t *testing.T) {
	s := ownStore(t, t.TempDir(), 0)
	other := filepath.Join(t.TempDir(), "mine", "a.txt")
	if err := os.MkdirAll(filepath.Dir(other), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s.Drop([]Taken{{Path: other}, {Path: "../a.txt"}, {Path: "journal/x"}})
	if _, err := os.Stat(other); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.o.Dir, "journal")); err != nil {
		t.Fatal(err)
	}
}

// TestCarrySaysTheLimitFirst: a machine that keeps less than the files take gets
// no copy.
func TestCarrySaysTheLimitFirst(t *testing.T) {
	s := ownStore(t, t.TempDir(), 1<<20)
	kept, err := s.Keep([]Taken{taken(t, s, "big.bin", strings.Repeat("x", 2<<20))})
	if err != nil {
		t.Fatal(err)
	}
	err = s.Carry(Agent{Machine: "devbox"}, "m1", kept)
	if err == nil || !strings.Contains(err.Error(), "devbox takes up to 1 MB") {
		t.Fatal(err)
	}
	if len(s.Copies()) != 0 {
		t.Fatal("a copy began")
	}
}
