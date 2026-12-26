//go:build linux || openbsd || dragonfly

package trpserver

import (
	"io/fs"
	"syscall"
)

func fileCtimeNano(fi fs.FileInfo) int64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return st.Ctim.Nano()
	}
	return 0
}
