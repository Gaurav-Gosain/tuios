//go:build !linux && !darwin && !freebsd && !openbsd && !netbsd && !dragonfly

package session

import "os"

func fileCtimeNano(os.FileInfo) int64 { return 0 }
