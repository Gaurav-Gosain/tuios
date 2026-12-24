package shellinteg

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/tarpack"
)

// TestArchiveMatchesFiles holds scripts.tar.gz to scripts/. The binary embeds
// the archive, so a script edited without go generate would ship the old copy.
func TestArchiveMatchesFiles(t *testing.T) {
	packed, err := tarpack.Unpack(scriptsArchive)
	if err != nil {
		t.Fatal(err)
	}
	disk := map[string][]byte{}
	err = filepath.WalkDir("scripts", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(p)
		disk[filepath.ToSlash(p)] = data
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(packed) != len(disk) {
		t.Errorf("the archive holds %d files and the folder %d; run go generate ./internal/shellinteg", len(packed), len(disk))
	}
	for name, want := range disk {
		if !bytes.Equal(packed[name], want) {
			t.Errorf("%s differs from its copy in the archive; run go generate ./internal/shellinteg", name)
		}
	}
}
