//go:build windows

package session

import (
	"os"
	"syscall"

	"golang.org/x/sys/windows"
)

const oNoFollow = 0

const oNonBlock = syscall.O_NONBLOCK

func holdPartFile(f *os.File) error {
	return lockPartByte(f, 0)
}

func claimStalePart(f *os.File) error {
	return lockPartByte(f, windows.LOCKFILE_EXCLUSIVE_LOCK)
}

func lockPartByte(f *os.File, flags uint32) error {
	return windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_FAIL_IMMEDIATELY|flags, 0, 1, 0, &windows.Overlapped{OffsetHigh: 0x7fffffff, Offset: 0xfffffffe})
}

func syncData(f *os.File) error { return f.Sync() }
