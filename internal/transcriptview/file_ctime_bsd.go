//go:build darwin || freebsd || netbsd

package transcriptview

import (
	"os"
	"syscall"
)

func fileCtimeNano(fi os.FileInfo) int64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return st.Ctimespec.Nano()
	}
	return 0
}
