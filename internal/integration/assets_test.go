package integration

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAssetArchiveMatchesFiles holds assets.tar.gz to its sources. It fails when a
// plugin file is edited without go generate, which would install the old one.
func TestAssetArchiveMatchesFiles(t *testing.T) {
	packed := assets()
	n := 0
	for _, root := range []string{"assets", "../../integrations/rex/tuios.lua", "../../integrations/omarchy/tuios.agents"} {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			n++
			name := strings.Replace(filepath.ToSlash(p), "../../integrations/", "assets/", 1)
			got, ok := packed[name]
			want, err := os.ReadFile(p)
			if !ok || !bytes.Equal(got, want) {
				t.Errorf("The archive differs from %s. Run go generate ./internal/integration.", p)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(packed) != n {
		t.Errorf("The archive has %d files. Expected %d. Run go generate ./internal/integration.", len(packed), n)
	}
}

// TestOmarchyPluginMatchesItsSource: the widget install writes into
// Omarchy's plugin folder is the one in integrations/omarchy, which the e2e
// test reads.
func TestOmarchyPluginMatchesItsSource(t *testing.T) {
	for _, name := range []string{"manifest.json", "Widget.qml", "tuios-menu"} {
		src, err := os.ReadFile(filepath.Join("..", "..", "integrations", "omarchy", OmarchyPluginID, name))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(src, assets()["assets/omarchy/"+OmarchyPluginID+"/"+name]) {
			t.Errorf("The archive differs from integrations/omarchy/%s/%s. Run go generate ./internal/integration.", OmarchyPluginID, name)
		}
	}
}

// TestRexLuaMatchesItsSource: the tuios.lua install writes into Rex's config
// folder is the one in integrations/rex, where its stub tests run.
func TestRexLuaMatchesItsSource(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "integrations", "rex", "tuios.lua"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(src, RexLua()) {
		t.Error("The archive differs from integrations/rex/tuios.lua. Run go generate ./internal/integration.")
	}
}
