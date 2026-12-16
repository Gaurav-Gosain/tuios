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
	never := func(bool) bool { return false }
	always := func(bool) bool { return true }
	focus := func(f bool) bool { return f }
	for _, tc := range []struct {
		body  string
		deny  bool
		allow func(focused bool) bool
	}{
		{"[appearance.selection]\nosc52_write = \"off\"\n", true, never},
		{"[appearance.selection]\nosc52_write = \"on\"\n", false, always},
		{"[appearance.selection]\nosc52_write = \"focused\"\n", false, focus},
		{"[appearance.selection]\nosc52_write = \"ask\"\n", false, focus},
		{"[appearance]\n", false, focus},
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
		o := options(settings.Settings{})
		if o.NoClipboardWrite != tc.deny {
			t.Errorf("%q: NoClipboardWrite %v, want %v", tc.body, o.NoClipboardWrite, tc.deny)
		}
		for _, focused := range []bool{true, false} {
			if got := o.AllowClipboardWrite("x", focused); got != tc.allow(focused) {
				t.Errorf("%q: a write from a pane with focus %v allowed %v, want %v", tc.body, focused, got, tc.allow(focused))
			}
		}
	}
}
