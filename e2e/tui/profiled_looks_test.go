package tuie2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProfiledDaemonStartsWithPinnedLooks(t *testing.T) {
	requireReal(t, "the test starts a daemon with a profiling server")
	base := t.TempDir()
	killDaemon(t, base)
	startDaemonWithPprof(t, base)
	path := filepath.Join(xdgDir(base, "XDG_CONFIG_HOME"), "tuios", "config.toml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(data); withPreV080Pins(got, false) != got {
		t.Fatal("The daemon started before the test configured the sidebar and the other display settings.")
	}
	if !strings.Contains(string(data), "[appearance.sidebar]\nenabled = false") {
		t.Fatal("The sidebar is enabled.")
	}
}
