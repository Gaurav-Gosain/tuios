package config

import (
	"errors"
	"path/filepath"
	"strings"
)

// ActionTogglePaneLog starts a log of the focused pane in the folder
// daemon.pane_log_dir names, or stops the pane's pipe when it has one.
const ActionTogglePaneLog = "toggle_pane_log"

// CheckPaneLogDir accepts the values of daemon.pane_log_dir: empty, an
// absolute path, or a path that starts with ~/.
func CheckPaneLogDir(dir string) error {
	switch {
	case dir == "":
		return nil
	case strings.ContainsRune(dir, 0):
		return errors.New("the folder cannot hold a NUL byte")
	case dir == "~" || strings.HasPrefix(dir, "~/") || filepath.IsAbs(dir):
		return nil
	}
	return errors.New("give an absolute path, or one that starts with ~/")
}
