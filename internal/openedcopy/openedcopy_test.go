package openedcopy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// FuzzPlaceStaysInside is the security boundary of the package: a name and a
// host the far machine chose must give a place inside root, one folder below
// the host's, with a name that is one element.
//
// The ways it could fail, written down first:
//   - a separator of either kind in the name making more than one element;
//   - "", "." or ".." as the name, or a name of dots only;
//   - a host name that climbs out of root;
//   - a control character or invalid UTF-8 reaching the name an opener gets;
//   - a long name cut in the middle of a rune.
func FuzzPlaceStaysInside(f *testing.F) {
	for _, seed := range [][2]string{
		{"build", "notes.md"},
		{"build", `..\..\x`},
		{"..", "../../x"},
		{"a/b", ".."},
		{"", "..."},
		{"build", "a\x00b\nc\x7f"},
		{"build", strings.Repeat("é", 200) + ".pdf"},
		{"build", "CON.txt"},
		{"build", "\xff\xfe"},
	} {
		f.Add(seed[0], seed[1])
	}
	root := filepath.Join(f.TempDir(), "opened")
	f.Fuzz(func(t *testing.T, host, name string) {
		p, err := PlaceFor(root, host, "/far/"+name, name)
		if err != nil {
			t.Fatalf("PlaceFor(%q, %q): %v", host, name, err)
		}
		rel, err := filepath.Rel(root, p.Path)
		if err != nil || !Inside(root, p.Path) {
			t.Fatalf("PlaceFor(%q, %q) = %s, outside %s", host, name, p.Path, root)
		}
		if parts := strings.Split(rel, string(filepath.Separator)); len(parts) != 3 {
			t.Fatalf("PlaceFor(%q, %q) = %s, want host/hash/name", host, name, rel)
		}
		base := filepath.Base(p.Path)
		if strings.Trim(base, ".") == "" || !utf8.ValidString(base) || len(base) > nameMax {
			t.Fatalf("SafeName(%q) = %q", name, base)
		}
		for _, r := range base {
			if r < 0x20 || r == 0x7f || r == '/' || r == '\\' {
				t.Fatalf("SafeName(%q) = %q holds %q", name, base, r)
			}
		}
	})
}

// TestWriteRecordDoesNotWriteThroughAPlantedTempLink is a security boundary: a
// link planted at the old fixed temporary name must not make WriteRecord write
// into the file the link names.
func TestWriteRecordDoesNotWriteThroughAPlantedTempLink(t *testing.T) {
	dir := t.TempDir()
	victim := filepath.Join(dir, "victim")
	if err := os.WriteFile(victim, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "record.json")
	if err := os.Symlink(victim, path+".tmp"); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	if err := WriteRecord(path, Record{Host: "h", Path: "/p"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(victim); string(got) != "keep" {
		t.Errorf("WriteRecord wrote through the planted link: the victim now holds %d bytes", len(got))
	}
	if _, ok := ReadRecord(path); !ok {
		t.Error("the record was not written")
	}
}

func TestCleanupKeepsEditedCopies(t *testing.T) {
	for _, action := range []string{"clear", "trim", "sweep"} {
		t.Run(action, func(t *testing.T) {
			root := t.TempDir()
			p, err := PlaceFor(root, "build", "/doc", "doc")
			if err != nil {
				t.Fatal(err)
			}
			if err = os.MkdirAll(p.Dir, 0700); err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(p.Path, []byte("initial"), 0600); err != nil {
				t.Fatal(err)
			}
			local, err := LocalFingerprint(p.Path, false)
			if err != nil {
				t.Fatal(err)
			}
			if err = WriteRecord(p.Record, Record{Host: "build", Path: "/doc", Local: local}); err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(p.Path, []byte("edited here"), 0600); err != nil {
				t.Fatal(err)
			}
			switch action {
			case "clear":
				_, _, err = Clear(root)
			case "trim":
				_, err = Trim(root, 0, "")
			case "sweep":
				_, err = Sweep(root, time.Hour, time.Now().Add(2*time.Hour))
			}
			if err != nil {
				t.Fatal(err)
			}
			if b, err := os.ReadFile(p.Path); err != nil || string(b) != "edited here" {
				t.Fatal(string(b), err)
			}
		})
	}
}
