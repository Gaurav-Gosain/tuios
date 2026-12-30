package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestKeyboardChoiceInReadOnlyInclude(t *testing.T) {
	path := useTempConfig(t)
	shared := filepath.Join(filepath.Dir(path), "shared.toml")
	if err := os.WriteFile(path, []byte("include = ['shared.toml']\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(shared, []byte("profile = 'simple'\n"), 0400); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadUserConfig()
	if err != nil || !cfg.Simple() {
		t.Fatal("Expected Simple controls")
	}
	m := NewOS(OSOptions{UserConfig: cfg})
	msg := m.SetProfile(config.ProfileKeyboard)().(welcomeSavedMsg)
	m.handleWelcomeSaved(msg)
	disk, err := config.LoadUserConfig()
	if err != nil {
		t.Fatal(err)
	}
	if disk.Simple() && (msg.err == nil || !cfg.Simple() || strings.Contains(lastNote(m), "Keyboard controls are on")) {
		t.Errorf("Simple controls remain on disk. The dialog says %q. The client uses Simple controls = %t.", lastNote(m), cfg.Simple())
	}
}
