//go:build linux

package procinfo

import (
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// PeerPID returns the pid of the process on the other end of a unix socket,
// as the kernel recorded it at connect time (SO_PEERCRED), or 0 when it does
// not say.
func PeerPID(conn net.Conn) int {
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return 0
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return 0
	}
	pid := 0
	_ = raw.Control(func(fd uintptr) {
		if cred, err := unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED); err == nil && cred != nil {
			pid = int(cred.Pid)
		}
	})
	return pid
}

// StartTime returns when process pid started, in clock ticks since boot
// (field 22 of /proc/<pid>/stat), and false when it cannot be read. It is
// parsed as a uint64 so a long uptime cannot overflow a 32-bit int.
func StartTime(pid int) (uint64, bool) {
	stat, ok := Stat(pid)
	if !ok {
		return 0, false
	}
	return statStart(stat)
}

// LiveStart returns the start time only for a process that has not ended. An
// ended process keeps its pid until its parent reads its exit.
func LiveStart(pid int) (uint64, bool) {
	stat, ok := Stat(pid)
	if !ok {
		return 0, false
	}
	if state, ok := statToken(stat, 3); !ok || strings.ContainsAny(state, "ZXx") {
		return 0, false
	}
	return statStart(stat)
}

// RunningStart returns the start time only for a process that can make progress.
func RunningStart(pid int) (uint64, bool) {
	stat, ok := Stat(pid)
	if !ok {
		return 0, false
	}
	state, ok := statToken(stat, 3)
	if !ok || strings.ContainsAny(state, "ZTXxt") {
		return 0, false
	}
	return statStart(stat)
}

func statStart(stat string) (uint64, bool) {
	tok, ok := statToken(stat, 22)
	if !ok {
		return 0, false
	}
	v, err := strconv.ParseUint(tok, 10, 64)
	return v, err == nil
}

// ExeID returns the device and inode of process pid's executable from
// /proc/<pid>/exe. Renaming or deleting a running binary keeps the same inode;
// execve into a different binary changes it.
func ExeID(pid int) (FileID, bool) {
	if pid <= 0 {
		return FileID{}, false
	}
	var st unix.Stat_t
	if err := unix.Stat("/proc/"+strconv.Itoa(pid)+"/exe", &st); err != nil {
		return FileID{}, false
	}
	return FileID{Dev: uint64(st.Dev), Ino: uint64(st.Ino)}, true
}

// UID returns the real user id process pid runs as: the owner of its
// /proc/<pid> folder.
func UID(pid int) (int, bool) {
	if pid <= 0 {
		return 0, false
	}
	fi, err := os.Stat("/proc/" + strconv.Itoa(pid))
	if err != nil {
		return 0, false
	}
	return FileOwner(fi)
}

// ParentPID returns a process's parent pid, field 4 of /proc/<pid>/stat.
func ParentPID(pid int) (int, bool) {
	stat, ok := Stat(pid)
	if !ok {
		return 0, false
	}
	return StatField(stat, 4)
}

// EnvVar reads one variable of the environment process pid was started with.
// /proc/<pid>/environ is readable only for a process of the same user, and a
// refusal reads as absent.
func EnvVar(pid int, name string) (string, bool) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/environ")
	if err != nil {
		return "", false
	}
	return EnvironVar(data, name)
}

// Environ reads the environment process pid was started with, once, and
// false when it cannot be read.
func Environ(pid int) (Env, bool) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/environ")
	if err != nil {
		return Env{}, false
	}
	return Env{block: data}, true
}

// Stat returns the contents of /proc/<pid>/stat, for StatField.
func Stat(pid int) (string, bool) {
	if pid <= 0 {
		return "", false
	}
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return "", false
	}
	return string(data), true
}

// StatField extracts one numeric field, numbered as proc(5) numbers them,
// from the contents of a /proc/<pid>/stat line.
func StatField(stat string, field int) (int, bool) {
	tok, ok := statToken(stat, field)
	if !ok {
		return 0, false
	}
	v, err := strconv.Atoi(tok)
	return v, err == nil
}

func statToken(stat string, field int) (string, bool) {
	rparen := strings.LastIndexByte(stat, ')')
	if rparen < 0 || rparen+2 >= len(stat) || field < 3 {
		return "", false
	}
	for token := range strings.FieldsSeq(stat[rparen+1:]) {
		if field == 3 {
			return token, true
		}
		field--
	}
	return "", false
}

// StartedAt returns when process pid started, as a wall clock time, and
// false when it cannot be read. Field 22 of /proc/<pid>/stat counts clock
// ticks since boot. Use CLOCK_BOOTTIME because /proc/stat rounds the boot
// time down to a second. A new process could otherwise predate an old file.
func StartedAt(pid int) (time.Time, bool) {
	ticks, ok := StartTime(pid)
	if !ok {
		return time.Time{}, false
	}
	var uptime unix.Timespec
	now := time.Now()
	if err := unix.ClockGettime(unix.CLOCK_BOOTTIME, &uptime); err != nil {
		return time.Time{}, false
	}
	const tick = time.Second / 100
	return now.Add(time.Duration(ticks)*tick - time.Duration(uptime.Nano())), true
}

// SessionID returns the id of the process session pid is in, which is the
// pid of the session's leader, and false when the kernel does not say.
func SessionID(pid int) (int, bool) {
	sid, err := unix.Getsid(pid)
	return sid, err == nil && sid > 0
}

// RSS is the resident memory of pid in bytes, from /proc/PID/statm.
func RSS(pid int) (int64, bool) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/statm")
	if err != nil {
		return 0, false
	}
	f := strings.Fields(string(data))
	if len(f) < 2 {
		return 0, false
	}
	pages, err := strconv.ParseInt(f[1], 10, 64)
	if err != nil {
		return 0, false
	}
	return pages * int64(os.Getpagesize()), true
}

// SessionMembers lists the pids of the processes in session sid, read from
// /proc. A process that exits during the scan may be listed or not.
func SessionMembers(sid int) []int {
	if sid <= 0 {
		return nil
	}
	ents, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	var out []int
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		if s, ok := SessionID(pid); ok && s == sid {
			out = append(out, pid)
		}
	}
	return out
}
