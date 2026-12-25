//go:build !windows

package session

import "os"

// WaitFileStampAt uses the device and inode from the original stat.
func WaitFileStampAt(_ string, info os.FileInfo) string { return WaitFileStamp(info) }
