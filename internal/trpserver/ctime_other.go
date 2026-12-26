//go:build !linux && !darwin && !freebsd && !openbsd && !netbsd && !dragonfly

package trpserver

import "io/fs"

func fileCtimeNano(fs.FileInfo) int64 { return 0 }
