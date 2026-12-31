//go:build windows

package session

import (
	"net"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const sioAFUnixGetPeerPID = 0x58000100

var procIsProcessInJob = windows.NewLazySystemDLL("kernel32.dll").NewProc("IsProcessInJob")

func holdChildrenInJob() *paneJob {
	j := &paneJob{pidOf: socketPeerPID}
	job, err := windows.CreateJobObject(nil, nil)
	if err == nil {
		err = windows.AssignProcessToJobObject(job, windows.CurrentProcess())
		if err != nil {
			_ = windows.CloseHandle(job)
		}
	}
	if err != nil {
		logPrintf("Warning: the daemon could not hold its processes in a job object: %v. Every local caller now counts as a pane, so nothing can act as the person.", err)
		j.member = func(int) (bool, bool) { return false, false }
		return j
	}
	j.works = true
	j.member = func(pid int) (bool, bool) {
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid)) //nolint:gosec // a process id fits
		if err != nil {
			return false, false
		}
		defer func() { _ = windows.CloseHandle(h) }()
		var in int32
		if r, _, _ := procIsProcessInJob.Call(uintptr(h), uintptr(job), uintptr(unsafe.Pointer(&in))); r == 0 {
			return false, false
		}
		return in != 0, true
	}
	return j
}

func socketPeerPID(conn net.Conn) int {
	sc, ok := conn.(syscall.Conn)
	if !ok {
		return 0
	}
	raw, err := sc.SyscallConn()
	if err != nil {
		return 0
	}
	var pid, n uint32
	_ = raw.Control(func(fd uintptr) {
		if err := windows.WSAIoctl(windows.Handle(fd), sioAFUnixGetPeerPID, nil, 0, (*byte)(unsafe.Pointer(&pid)), uint32(unsafe.Sizeof(pid)), &n, nil, 0); err != nil {
			pid = 0
		}
	})
	return returnedPeerPID(pid, n)
}

func returnedPeerPID(pid, n uint32) int {
	if n != 0 && n != uint32(unsafe.Sizeof(pid)) {
		return 0
	}
	return int(pid)
}
