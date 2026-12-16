package term

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/adrg/xdg"

	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
)

func TestOSC52WriteOffReachesTheTerminal(t *testing.T) {
	t.Cleanup(xdg.Reload)
	for _, tc := range []struct {
		body string
		deny bool
	}{
		{"[appearance.selection]\nosc52_write = \"off\"\n", true},
		{"[appearance.selection]\nosc52_write = \"on\"\n", false},
	} {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "tuios"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "tuios", "config.toml"), []byte(tc.body), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("XDG_CONFIG_HOME", dir)
		xdg.Reload()
		if got := options(settings.Settings{}).NoClipboardWrite; got != tc.deny {
			t.Errorf("%q: NoClipboardWrite %v, want %v", tc.body, got, tc.deny)
		}
	}
}
