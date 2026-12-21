//go:build aix || dragonfly || illumos || openbsd || solaris

package review

import "syscall"

func ctimeOf(st *syscall.Stat_t) int64 { return st.Ctim.Nano() }
