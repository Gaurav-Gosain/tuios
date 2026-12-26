//go:build linux || openbsd || dragonfly

package session

import (
	"os"
	"syscall"
)

func fileCtimeNano(fi os.FileInfo) int64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return st.Ctim.Nano()
	}
	return 0
}
