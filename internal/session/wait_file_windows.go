package session

import (
	"os"

	"golang.org/x/sys/windows"
)

// WaitFileStampAt reads the volume and file index, which os.Stat omits on Windows.
func WaitFileStampAt(path string, info os.FileInfo) string {
	if info == nil {
		return "missing"
	}
	f, err := os.Open(path)
	if err != nil {
		return WaitFileStamp(info)
	}
	defer func() { _ = f.Close() }()
	var data windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &data) != nil {
		return WaitFileStamp(info)
	}
	return waitFileStamp(info, uint64(data.VolumeSerialNumber), uint64(data.FileIndexHigh)<<32|uint64(data.FileIndexLow))
}
