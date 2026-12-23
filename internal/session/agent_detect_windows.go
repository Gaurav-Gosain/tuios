//go:build windows

package session

import (
	"errors"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const foregroundIsGroup = false

const (
	processTableMax = 64 << 20
	commandLineMax  = 64<<10 + 16
)

const processTableFresh = 2 * agentExitProbeInterval

var processTable struct {
	sync.Mutex
	buf   []byte
	at    time.Time
	table procTable
	ok    bool
}

func currentProcTable() (procTable, bool) { return procTableYounger(processTableFresh) }

func freshProcTable() (procTable, bool) { return procTableYounger(0) }

func procTableYounger(age time.Duration) (procTable, bool) {
	c := &processTable
	c.Lock()
	defer c.Unlock()
	if c.ok && time.Since(c.at) < age {
		return c.table, true
	}
	var t procTable
	c.buf, t, c.ok = readProcTable(c.buf)
	if c.ok {
		c.table, c.at = t, time.Now()
	}
	return t, c.ok
}

func readProcTable(buf []byte) ([]byte, procTable, bool) {
	if len(buf) == 0 {
		buf = make([]byte, 512<<10)
	}
	for range 4 {
		var need uint32
		err := windows.NtQuerySystemInformation(windows.SystemProcessInformation,
			unsafe.Pointer(&buf[0]), uint32(len(buf)), &need)
		switch {
		case err == nil:
			return buf, newProcTable(parseProcTable(buf)), true
		case errors.Is(err, windows.STATUS_INFO_LENGTH_MISMATCH):
			size := max(int(need)+64<<10, 2*len(buf))
			if size > processTableMax {
				return buf, procTable{}, false
			}
			buf = make([]byte, size)
		default:
			return buf, procTable{}, false
		}
	}
	return buf, procTable{}, false
}

func parseProcTable(buf []byte) []tableProc {
	var rows []tableProc
	size := int(unsafe.Sizeof(windows.SYSTEM_PROCESS_INFORMATION{}))
	for off := 0; off+size <= len(buf); {
		p := (*windows.SYSTEM_PROCESS_INFORMATION)(unsafe.Pointer(&buf[off]))
		rows = append(rows, tableProc{
			pid:     int(p.UniqueProcessID),
			ppid:    int(p.InheritedFromUniqueProcessID),
			created: p.CreateTime,
			name:    p.ImageName.String(),
		})
		if p.NextEntryOffset == 0 {
			break
		}
		off += int(p.NextEntryOffset)
	}
	return rows
}

func readForegroundPGID(pid int) (int, bool) {
	if pid <= 0 {
		return 0, false
	}
	t, ok := currentProcTable()
	if !ok {
		return 0, false
	}
	return tableLeader(t, pid)
}

func freshForegroundPGID(pid int) (int, bool) {
	if pid <= 0 {
		return 0, false
	}
	t, ok := freshProcTable()
	if !ok {
		return 0, false
	}
	return tableLeader(t, pid)
}

func tableLeader(t procTable, pid int) (int, bool) {
	return consoleLeader(t, pid, func(p int) procProbe { return probeProcess(t, p) })
}

func probeProcess(t procTable, pid int) procProbe {
	h, err := openProcess(pid)
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return procProbe{readable: true}
	}
	if err != nil {
		return procProbe{}
	}
	defer func() { _ = windows.CloseHandle(h) }()
	created, exited, ok := processTimes(h)
	if !ok {
		return procProbe{}
	}
	p := procProbe{readable: true, alive: !exited && created == t.procs[pid].created}
	var host uintptr
	if windows.NtQueryInformationProcess(h, windows.ProcessConsoleHostProcess,
		unsafe.Pointer(&host), uint32(unsafe.Sizeof(host)), nil) == nil {
		p.console, p.consoleKnown = int(host&^3), true
	}
	return p
}

func openProcess(pid int) (windows.Handle, error) {
	return windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid)) //nolint:gosec // a process id fits
}

func processTimes(h windows.Handle) (created int64, exited, ok bool) {
	var start, end, kernel, user windows.Filetime
	if windows.GetProcessTimes(h, &start, &end, &kernel, &user) != nil {
		return 0, false, false
	}
	return int64(start.HighDateTime)<<32 | int64(start.LowDateTime), end != windows.Filetime{}, true
}

func readProcessInfo(pid int) foregroundInfo {
	if pid <= 0 {
		return foregroundInfo{}
	}
	t, ok := currentProcTable()
	if !ok {
		return foregroundInfo{}
	}
	return processInfo(t, pid)
}

func processInfo(t procTable, pid int) foregroundInfo {
	row, ok := t.procs[pid]
	if !ok {
		return foregroundInfo{}
	}
	info := foregroundInfo{comm: row.name}
	if n := len(row.name) - len(".exe"); n > 0 && strings.EqualFold(row.name[n:], ".exe") {
		info.comm = row.name[:n]
	}
	h, err := openProcess(pid)
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return foregroundInfo{}
	}
	if err != nil {
		return info
	}
	defer func() { _ = windows.CloseHandle(h) }()
	if created, exited, ok := processTimes(h); !ok || exited || created != row.created {
		return foregroundInfo{}
	}
	info.exe = imagePath(h)
	if line, ok := commandLine(h); ok {
		if argv, err := windows.DecomposeCommandLine(line); err == nil {
			info.argv = argv
		}
	}
	return info
}

func imagePath(h windows.Handle) string {
	for _, n := range []uint32{windows.MAX_PATH, windows.MAX_LONG_PATH} {
		buf := make([]uint16, n)
		size := n
		err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size)
		if err == nil {
			return windows.UTF16ToString(buf[:size])
		}
		if !errors.Is(err, windows.ERROR_INSUFFICIENT_BUFFER) {
			return ""
		}
	}
	return ""
}

func commandLine(h windows.Handle) (string, bool) {
	size := uint32(1 << 10)
	for range 3 {
		buf := make([]byte, size)
		var need uint32
		err := windows.NtQueryInformationProcess(h, windows.ProcessCommandLineInformation,
			unsafe.Pointer(&buf[0]), size, &need)
		switch {
		case err == nil:
			return (*windows.NTUnicodeString)(unsafe.Pointer(&buf[0])).String(), true
		case (errors.Is(err, windows.STATUS_INFO_LENGTH_MISMATCH) || errors.Is(err, windows.STATUS_BUFFER_TOO_SMALL)) &&
			need > size && need >= uint32(unsafe.Sizeof(windows.NTUnicodeString{})) && need <= commandLineMax:
			size = need
		default:
			return "", false
		}
	}
	return "", false
}

func foregroundGroup(leader, limit, depth int) func(yield func(foregroundInfo) bool) {
	return func(yield func(foregroundInfo) bool) {
		t, ok := currentProcTable()
		if !ok {
			return
		}
		t.walk(leader, limit, depth, func(pid int) foregroundInfo { return processInfo(t, pid) })(yield)
	}
}

func readExe(int) string { return "" }
