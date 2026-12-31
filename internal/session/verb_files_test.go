package session

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

func TestFileListOrdersDirectoriesFirstAndNumbersNaturally(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"z10", "z2"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"a10", "a2"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	params, err := jsonx.Marshal(map[string]string{"dir": dir})
	if err != nil {
		t.Fatal(err)
	}
	result, verr := new(Daemon).verbFileList(nil, params)
	if verr != nil {
		t.Fatal(verr)
	}
	var names []string
	for _, entry := range result.(map[string]any)["entries"].([]FileInfo) {
		names = append(names, entry.Name)
	}
	if want := []string{"z2", "z10", "a2", "a10"}; !slices.Equal(names, want) {
		t.Errorf("file order = %q, want %q", names, want)
	}
}
