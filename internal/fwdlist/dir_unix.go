//go:build !windows

package fwdlist

import (
	"path/filepath"

	"github.com/Gaurav-Gosain/tuios/internal/sockpath"
)

// Dir is the folder of the control sockets of this user's forwards.
func Dir() string { return filepath.Join(sockpath.BaseDir(), "forwards") }
