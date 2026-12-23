//go:build !(darwin || dragonfly || freebsd || linux || solaris || aix)

package termio

import (
	"encoding/json"
	"os"
)

func saveMode(*os.File) json.RawMessage { return nil }

func restoreMode(json.RawMessage) {}
