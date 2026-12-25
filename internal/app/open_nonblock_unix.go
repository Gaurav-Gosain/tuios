//go:build unix

package app

import (
	"os"
	"syscall"
)

const openNonblock = syscall.O_NONBLOCK

const openNoFollow = syscall.O_NOFOLLOW

func singleOwnedFile(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && st.Nlink == 1 && ownedByMe(info)
}
