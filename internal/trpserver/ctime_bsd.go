//go:build darwin || freebsd || openbsd || netbsd || dragonfly

package trpserver

import (
	"io/fs"
	"syscall"
)

func fileCtimeNano(fi fs.FileInfo) int64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return st.Ctimespec.Nano()
	}
	return 0
}
