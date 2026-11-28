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

// The Windows half of the foreground-process resolver. Windows has no process
// groups, and a console does not say which of its processes reads input, so
// the pane's foreground is picked from the parent pid tree: consoleLeader in
// agent_detect_tree.go holds the rules, and this file feeds them.
//
// One NtQuerySystemInformation(SystemProcessInformation) call lists every
// process with its parent pid, creation time and image name. It is the one
// read a detection pass makes: the table is kept for processTableFresh, so
// every pane of every session, and every walk behind a wrapper, reads the
// same snapshot. The rest is asked of a handle opened with
// PROCESS_QUERY_LIMITED_INFORMATION, which an ordinary user gets for every
// process it owns, and only for the processes a rule reaches: its creation
// and exit times, the console host (NtQueryInformationProcess class 49,
// undocumented), the image path and the command line. No cgo, no subprocess.
//
// A process another user or the system owns refuses the handle. The table
// still names it, so comm is there and exe and argv are empty: detection then
// rests on comm alone, and a manifest that asks for more refuses the process.
// A refused child that would be the pane's foreground is the foreground, read
// by comm only, as darwin keeps a process it may not read: the pane is not
// called idle while it runs a program tuios may not open. Only a table that
// cannot be read, or a pane whose root has exited, gives no reading at all.

// foregroundIsGroup is false: readForegroundPGID returns the pid of the
// program on the pane's console, which is no process group. Nothing may signal
// it as one, publish it as one, or take it as proof that the shell is at its
// prompt. PowerShell runs cmdlets, scripts and Read-Host in its own process,
// so a shell with no child on its console is often busy.
const foregroundIsGroup = false

const (
	// processTableMax bounds the buffer the process table is read into.
	processTableMax = 64 << 20
	// commandLineMax bounds the buffer a command line is read into: 32767
	// UTF-16 characters, the most Windows allows, and the string header.
	commandLineMax = 64<<10 + 16
)

// processTableFresh is how long one read of the process table answers, and
// it is held between two bounds. Output probes an owned agent pane that
// prints every agentExitProbeInterval; at twice that, such a pane costs at
// most two reads a second, not one per probe. Detection passes are at least
// a second apart (daemon.agent_detect_seconds is whole seconds), and this is
// at most half of that: a pass reads every pane of every session within a
// few milliseconds, so it reads one snapshot, and the next pass never finds
// the last pass's table still fresh. A pass that starts on a table an output
// probe read just under this long ago may still read a second one partway
// through. A read outside a pass (herdr, explain-agent-detect) reuses a
// table this young or reads its own.
const processTableFresh = 2 * agentExitProbeInterval

// processTable caches the last snapshot and the buffer it was read into. The
// lock is held across a read, so callers that arrive together share it.
var processTable struct {
	sync.Mutex
	buf   []byte
	at    time.Time
	table procTable
	ok    bool
}

// currentProcTable is the process table, read again when the last one is
// older than processTableFresh.
func currentProcTable() (procTable, bool) { return procTableYounger(processTableFresh) }

// freshProcTable reads the process table now, whatever the cache holds, and
// keeps it for the reads that follow.
func freshProcTable() (procTable, bool) { return procTableYounger(0) }

// procTableYounger is the cached table when it is younger than age, else a
// new read, which the cache then keeps.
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

// readProcTable reads every process into buf, grown when the kernel says it
// is too small, and returns the buffer for the next read.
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
			// Room for processes that start before the next call. Growing at
			// least twofold keeps a short answer from shrinking the buffer.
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

// parseProcTable reads the SYSTEM_PROCESS_INFORMATION records the kernel
// chained through buf. The image name points into buf and is copied out.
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

// readForegroundPGID returns the program that holds the console of the pane
// whose root process is pid, by consoleLeader's rules.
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

// freshForegroundPGID is readForegroundPGID on a table read now. A check that
// types into the pane once it reads the shell must not decide on a cached
// table: a program started since the snapshot would read as the shell at its
// prompt and be typed into.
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

// tableLeader is consoleLeader over t, probing the processes it names.
func tableLeader(t procTable, pid int) (int, bool) {
	return consoleLeader(t, pid, func(p int) procProbe { return probeProcess(t, p) })
}

// probeProcess reads whether pid is still the process the table listed and
// running, and which console host it is attached to.
func probeProcess(t procTable, pid int) procProbe {
	h, err := openProcess(pid)
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		// No process has the pid: it exited after the snapshot.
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
		// The low two bits are flags, not part of the pid.
		p.console, p.consoleKnown = int(host&^3), true
	}
	return p
}

// openProcess opens pid for the queries a limited handle allows.
func openProcess(pid int) (windows.Handle, error) {
	return windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid)) //nolint:gosec // a process id fits
}

// processTimes reads when the process behind h was created, in the table's
// 100 ns ticks, and whether it has exited, with ok false when they cannot be
// read. The creation time tells the process the table listed from one that
// took its pid since: Windows gives a freed pid to the next process that
// asks, often the next one the same shell starts, and read as the old one it
// would give the old name with the new program's path and arguments. The exit
// time is 0 while the process runs. The exit code cannot say so, since a
// process may exit with 259, STILL_ACTIVE, and a handle keeps it to be read.
func processTimes(h windows.Handle) (created int64, exited, ok bool) {
	var start, end, kernel, user windows.Filetime
	if windows.GetProcessTimes(h, &start, &end, &kernel, &user) != nil {
		return 0, false, false
	}
	return int64(start.HighDateTime)<<32 | int64(start.LowDateTime), end != windows.Filetime{}, true
}

// readProcessInfo reads the three descriptions of a process. comm is the
// table's image name without ".exe", so it is there when the process cannot
// be opened; exe and argv need the handle.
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

// processInfo is readProcessInfo against one table. A pid the table does not
// list, that no process holds now or another process holds by now, or whose
// process has exited, reads as nothing: the process is gone. Only a process
// that refuses the handle keeps the table's comm.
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

// imagePath is the full Win32 path of the process's executable, "" when it
// cannot be read.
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

// commandLine is the process's command line (class 60, Windows 8.1 and
// later). The kernel answers with a UNICODE_STRING whose text follows it in
// the same buffer. A size the kernel asks for is taken only when it is more
// than the buffer had, holds the string's header, and is within
// commandLineMax; anything else ends the read.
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

// foregroundGroup walks the descendants of leader, depth first, reading at
// most limit processes no deeper than depth, all from one snapshot. Windows
// has no group to bound the walk, so every descendant is in it; the walk only
// runs behind a wrapper, whose children are the program it started.
func foregroundGroup(leader, limit, depth int) func(yield func(foregroundInfo) bool) {
	return func(yield func(foregroundInfo) bool) {
		t, ok := currentProcTable()
		if !ok {
			return
		}
		t.walk(leader, limit, depth, func(pid int) foregroundInfo { return processInfo(t, pid) })(yield)
	}
}
