package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConfigSavePreservesUnresolvedSymlink(t *testing.T) {
	dir := t.TempDir()
	for _, dest := range []string{"missing.toml", "cycle.toml"} {
		p := filepath.Join(dir, "link-"+dest)
		if dest == "cycle.toml" {
			dest = filepath.Base(p)
		}
		if err := os.Symlink(dest, p); err != nil {
			t.Skip(err)
		}
		if s, err := stageFile(p, []byte("answer = 7\n"), true); err == nil {
			_ = os.Remove(s.tmp)
			t.Error("staged a replacement for an unresolved link")
		}
		if err := writeConfigBytes([]byte("answer = 7\n"), p); err == nil {
			t.Error("replaced an unresolved link")
		}
		if got, err := os.Readlink(p); err != nil || got != dest {
			t.Errorf("link now %q, %v", got, err)
		}
	}
}
