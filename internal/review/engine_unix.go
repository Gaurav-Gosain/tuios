//go:build unix

package review

import (
	"os"
	"syscall"
)

const openNoWait = syscall.O_NONBLOCK

func fillSys(fp *fingerprint, fi os.FileInfo) {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		fp.ino = uint64(st.Ino)
		fp.ctime = ctimeOf(st)
	}
}
