// Package clipgate applies appearance.selection.osc52_write of the tuios
// config to the panes of the GUI clients.
package clipgate

import (
	"os"
	"sync"
	"time"

	"github.com/adrg/xdg"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

var cache struct {
	sync.Mutex
	path string
	mod  time.Time
	size int64
	mode string
}

// Mode returns appearance.selection.osc52_write from the tuios config file,
// or focused when the file sets none. It reads the file again only when the
// file changes, and creates no config file.
func Mode() string {
	path, err := xdg.SearchConfigFile("tuios/config.toml")
	if err != nil {
		return config.OSC52WriteFocused
	}
	fi, err := os.Stat(path)
	if err != nil {
		return config.OSC52WriteFocused
	}
	cache.Lock()
	defer cache.Unlock()
	if cache.mode != "" && cache.path == path && cache.mod.Equal(fi.ModTime()) && cache.size == fi.Size() {
		return cache.mode
	}
	mode := config.OSC52WriteFocused
	if cfg, err := config.LoadExistingUserConfig(); err == nil && cfg != nil && cfg.Appearance.Selection.OSC52Write != "" {
		mode = cfg.Appearance.Selection.OSC52Write
	}
	cache.path, cache.mod, cache.size, cache.mode = path, fi.ModTime(), fi.Size(), mode
	return mode
}

// Allows reports whether a pane may set the clipboard: never with off,
// always with on, and otherwise only while the pane has the keyboard focus.
// The GUI clients cannot ask, so ask counts as focused.
func Allows(focused bool) bool {
	switch Mode() {
	case config.OSC52WriteOff:
		return false
	case config.OSC52WriteOn:
		return true
	}
	return focused
}

// Off reports whether the tuios config lets no pane set the clipboard.
func Off() bool { return Mode() == config.OSC52WriteOff }
