package config

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestPairingFolders(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	roots := []string{"~/dev", "~/Downloads"}
	edit, err := PlanPairingFolders(path, "phone", nil, nil, []string{"list", "files"}, "test-pair", roots)
	if err != nil {
		t.Fatal(err)
	}
	if err := edit.Grant.Write(); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadLayered(path, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"files_roots", "files_read_roots"} {
		got, ok := lookupPath(cfg.Merged(), []string{"hosts", "phone", name})
		if !ok || !reflect.DeepEqual(got, []any{"~/dev", "~/Downloads"}) {
			t.Fatalf("%s = %#v", name, got)
		}
	}
}
