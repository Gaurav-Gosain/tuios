package tour

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/tarpack"
)

// TestArchiveMatchesFiles holds tours.tar.bz2 to tours/ and to the tours next to
// the release notes. The binary reads the
// archive, so a tour edited without go generate would ship the old text.
func TestArchiveMatchesFiles(t *testing.T) {
	packed, err := tarpack.Unpack(archive)
	if err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob("tours/*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("no tours in tours/: %v", err)
	}
	news, err := filepath.Glob("../../docs/release-notes/*.tour.json")
	if err != nil {
		t.Fatal(err)
	}
	files = append(files, news...)
	if len(packed) != len(files) {
		t.Errorf("the archive holds %d files and the folder %d; run go generate ./internal/tour", len(packed), len(files))
	}
	for _, name := range files {
		want, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(packed[filepath.ToSlash(name)], want) {
			t.Errorf("%s differs from its copy in the archive; run go generate ./internal/tour", name)
		}
	}
}

// TestToursAreShort holds every tour to the promise that it is over in under a
// minute: few steps, short sentences, one look.
func TestToursAreShort(t *testing.T) {
	seen := map[string]bool{}
	for _, tr := range load() {
		if tr.ID == "" || tr.Title == "" || tr.About == "" || seen[tr.ID] {
			t.Errorf("tour %q needs an id of its own, a title and one line about it", tr.ID)
		}
		seen[tr.ID] = true
		most := 6
		if tr.Version != "" {
			most = 5
		}
		always, either := 0, map[string]int{}
		for _, s := range tr.Steps {
			if s.If == "" {
				always++
			} else {
				either[s.If]++
			}
			if s.Title == "" || s.Text == "" {
				t.Errorf("%s: a step has no title or no text", tr.ID)
			}
			if all := s.Title + s.Text + s.Mouse; strings.ContainsAny(all, "—;!") || strings.Contains(all, "TUIOS") {
				t.Errorf("%s: %q is not in the plain style", tr.ID, all)
			}
			for _, line := range strings.Split(s.Text+". "+s.Mouse, ". ") {
				if n := len(strings.Fields(line)); n > 20 {
					t.Errorf("%s: a sentence of %d words: %q", tr.ID, n, line)
				}
			}
		}
		n := always + max(either["panes"], either["no-panes"]) + max(either["tiled"], either["floating"]) + either["menu"]
		if n > most {
			t.Errorf("%s has %d steps, and %d is the most", tr.ID, n, most)
		}
	}
}
