//go:build linux

package panescope

import (
	"cmp"
	"encoding/binary"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const (
	cgroupRoot = "/sys/fs/cgroup"
	restWait   = 3 * time.Second
	restStep   = 200 * time.Millisecond
	workWatch  = 10 * time.Second
	workCPU    = workWatch / 100
	workChars  = 4096
)

func managerRoot() string {
	parts := strings.Split(cgroupOf(os.Getpid()), "/")
	for i, part := range parts {
		if strings.HasPrefix(part, "user@") && strings.HasSuffix(part, ".service") {
			return filepath.Join(cgroupRoot, filepath.Join(parts[:i+1]...))
		}
	}
	uid := strconv.Itoa(os.Getuid())
	return filepath.Join(cgroupRoot, "user.slice", "user-"+uid+".slice", "user@"+uid+".service")
}

func scopeDirs(pattern string) []string {
	root := managerRoot()
	var out []string
	for _, deep := range []string{"", "*.slice", "*.slice/*.slice"} {
		found, _ := filepath.Glob(filepath.Join(root, deep, pattern))
		out = append(out, found...)
	}
	return out
}

func programsIn(dir string) []int {
	var out []int
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.Name() != "cgroup.procs" {
			return nil
		}
		raw, _ := os.ReadFile(path)
		for _, f := range strings.Fields(string(raw)) {
			if pid, err := strconv.Atoi(f); err == nil && pid > 0 {
				out = append(out, pid)
			}
		}
		return nil
	})
	return out
}

func namesOf(pids []int) []string {
	names := map[string]bool{}
	for _, pid := range pids {
		if raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/comm"); err == nil {
			names[strings.TrimSpace(string(raw))] = true
		}
	}
	return slices.Sorted(maps.Keys(names))
}

func endRest(pid int, sessions func(string) (int, error), logf func(string, ...any)) func() {
	if _, ok := serviceSlice(); !ok {
		return func() {}
	}
	name := Name(pid)
	if has := filepath.Base(cgroupOf(pid)); isScopeOf(has, pid) {
		name = has
	}
	return func() {
		var pids []int
		var dir string
		for end := time.Now().Add(restWait); ; time.Sleep(restStep) {
			dirs := scopeDirs(name)
			if len(dirs) != 1 {
				return
			}
			dir = dirs[0]
			if pids = programsIn(dir); len(pids) == 0 {
				return
			}
			if time.Now().After(end) {
				break
			}
		}
		before, err := workOf(dir)
		time.Sleep(workWatch)
		if pids = programsIn(dir); len(pids) == 0 || slices.Contains(pids, pid) || slices.Contains(pids, os.Getpid()) {
			return
		}
		count, names := len(pids), strings.Join(namesOf(pids), ", ")
		if why := keepFor(dir, pids, before, err, sessions); why != "" {
			logf("%d programs of a closed pane still run in %s (%s). tuios leaves them: %s", count, name, names, why)
			return
		}
		e := &enc{}
		e.str(name)
		e.str("replace")
		if err := managerCall("StopUnit", "ss", e.b); err != nil {
			logf("%d programs of a closed pane still run in %s (%s). systemd did not stop them: %v", count, name, names, err)
			return
		}
		logf("Stopped %d programs that a closed pane left in %s (%s)", count, name, names)
	}
}

func keepFor(dir string, pids []int, before work, err error, sessions func(string) (int, error)) string {
	after, err2 := workOf(dir)
	if err = cmp.Or(err, err2); err == nil && after.since(before) {
		return "they still work"
	}
	var held map[uint32]int
	if err == nil {
		held, err = socketsOf(pids)
	}
	var socks []sock
	if err == nil {
		socks, err = allSockets()
	}
	if err != nil {
		return "tuios cannot tell what they do: " + err.Error()
	}
	if why := servesFor(socks, held); why != "" {
		return why
	}
	return daemonsIn(pids, socks, held, sessions)
}

func daemonsIn(pids []int, socks []sock, held map[uint32]int, sessions func(string) (int, error)) string {
	asked := map[int]bool{}
	for _, s := range socks {
		pid, path := held[s.inode], strings.TrimRight(strings.TrimPrefix(s.name, unixPrefix), "\x00")
		if pid == 0 || s.state != sockListen {
			continue
		}
		if _, err := os.Stat(path + ".pid"); err != nil {
			continue
		}
		n, err := sessions(path)
		if err != nil {
			return "a tuios daemon among them does not answer"
		}
		if n > 0 {
			return "a tuios daemon among them has sessions"
		}
		asked[pid] = true
	}
	for _, pid := range pids {
		raw, _ := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
		args := strings.Split(string(raw), "\x00")
		if slices.Contains(args, "restart-server") || slices.Contains(args, "daemon") && !asked[pid] {
			return "one of them starts or runs a daemon"
		}
	}
	return ""
}

type work struct {
	cpu         time.Duration
	disk, chars uint64
	pids        []int
}

func (w work) since(old work) bool {
	return w.cpu-old.cpu > workCPU || w.disk != old.disk || w.chars > old.chars+workChars ||
		slices.ContainsFunc(w.pids, func(pid int) bool { return !slices.Contains(old.pids, pid) })
}

func workOf(dir string) (work, error) {
	w := work{pids: programsIn(dir)}
	raw, err := os.ReadFile(filepath.Join(dir, "cpu.stat"))
	if err != nil {
		return w, err
	}
	w.cpu = time.Duration(sumOf(string(raw), "usage_usec ")) * time.Microsecond
	raw, _ = os.ReadFile(filepath.Join(dir, "io.stat"))
	w.disk = sumOf(strings.ReplaceAll(string(raw), " ", "\n"), "rbytes=", "wbytes=")
	for _, pid := range w.pids {
		raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/io")
		if err != nil && !gone(err) {
			return w, err
		}
		w.chars += sumOf(string(raw), "rchar: ", "wchar: ")
	}
	return w, nil
}

func sumOf(text string, keys ...string) (sum uint64) {
	for line := range strings.Lines(text) {
		for _, key := range keys {
			if v, ok := strings.CutPrefix(line, key); ok {
				n, _ := strconv.ParseUint(strings.TrimSpace(v), 10, 64)
				sum += n
			}
		}
	}
	return sum
}

func gone(err error) bool { return errors.Is(err, fs.ErrNotExist) || errors.Is(err, unix.ESRCH) }

func socketsOf(pids []int) (map[uint32]int, error) {
	own, err := os.Readlink("/proc/self/ns/net")
	if err != nil {
		return nil, err
	}
	held := map[uint32]int{}
	for _, pid := range pids {
		proc := "/proc/" + strconv.Itoa(pid)
		net, err := os.Readlink(proc + "/ns/net")
		if gone(err) {
			continue
		}
		if err == nil && net != own {
			err = errors.New("one has a network of its own")
		}
		var fds []os.DirEntry
		if err == nil {
			fds, err = os.ReadDir(proc + "/fd")
		}
		if err != nil && !gone(err) {
			return nil, err
		}
		for _, fd := range fds {
			link, _ := os.Readlink(proc + "/fd/" + fd.Name())
			if rest, ok := strings.CutPrefix(link, "socket:["); ok {
				if n, err := strconv.ParseUint(strings.TrimSuffix(rest, "]"), 10, 32); err == nil {
					held[uint32(n)] = pid
				}
			}
		}
	}
	return held, nil
}

func allSockets() ([]sock, error) {
	socks, err := unixSockets()
	if err != nil {
		return nil, err
	}
	for _, table := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		raw, err := os.ReadFile(table)
		if err != nil && !gone(err) {
			return nil, err
		}
		socks = append(socks, tcpListeners(string(raw))...)
	}
	return socks, nil
}

type sock struct {
	inode uint32
	peer  uint32
	state uint8
	name  string
}

const (
	sockOpen   = 1
	sockListen = 10
	unixPrefix = "unix:"
	tcpPrefix  = "tcp:"
)

func servesFor(socks []sock, held map[uint32]int) string {
	served := map[string]bool{}
	for _, s := range socks {
		if held[s.inode] == 0 || s.state != sockListen {
			continue
		}
		if strings.HasPrefix(s.name, tcpPrefix) {
			return "one of them listens on TCP port " + strings.TrimPrefix(s.name, tcpPrefix)
		}
		served[s.name] = true
	}
	for _, s := range socks {
		if held[s.inode] != 0 && s.state == sockOpen && s.name != "" && served[s.name] && s.peer != 0 && held[s.peer] == 0 {
			return "a program outside the pane is connected to one of them"
		}
	}
	return ""
}

func tcpListeners(table string) []sock {
	var out []sock
	for line := range strings.Lines(table) {
		f := strings.Fields(line)
		if len(f) < 10 || f[3] != "0A" {
			continue
		}
		_, near, _ := strings.Cut(f[1], ":")
		port, err := strconv.ParseUint(near, 16, 16)
		inode, err2 := strconv.ParseUint(f[9], 10, 32)
		if err == nil && err2 == nil {
			out = append(out, sock{inode: uint32(inode), state: sockListen, name: tcpPrefix + strconv.FormatUint(port, 10)})
		}
	}
	return out
}

const (
	unixReqLen   = unix.SizeofNlMsghdr + 24
	unixMsgLen   = 16
	unixShowName = 1
	unixShowPeer = 4
	unixAttrName = 0
	unixAttrPeer = 2
)

var errSocketList = errors.New("the kernel gave no complete list of sockets")

func unixSockets() ([]sock, error) {
	fd, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, unix.NETLINK_SOCK_DIAG)
	if err != nil {
		return nil, err
	}
	defer func() { _ = unix.Close(fd) }()
	if err := unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &unix.Timeval{Sec: 1}); err != nil {
		return nil, err
	}
	var req [unixReqLen]byte
	binary.NativeEndian.PutUint32(req[0:], unixReqLen)
	binary.NativeEndian.PutUint16(req[4:], unix.SOCK_DIAG_BY_FAMILY)
	binary.NativeEndian.PutUint16(req[6:], unix.NLM_F_REQUEST|unix.NLM_F_DUMP)
	req[16] = unix.AF_UNIX
	binary.NativeEndian.PutUint32(req[20:], 1<<sockOpen|1<<sockListen)
	binary.NativeEndian.PutUint32(req[28:], unixShowName|unixShowPeer)
	if err := unix.Sendto(fd, req[:], 0, &unix.SockaddrNetlink{Family: unix.AF_NETLINK}); err != nil {
		return nil, err
	}
	var out []sock
	buf := make([]byte, 32<<10)
	for {
		n, _, flags, _, err := unix.Recvmsg(fd, buf, nil, 0)
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			return nil, err
		}
		if flags&unix.MSG_TRUNC != 0 || n == 0 {
			return nil, errSocketList
		}
		for b := buf[:n]; len(b) >= unix.SizeofNlMsghdr; {
			size := int(binary.NativeEndian.Uint32(b))
			if size < unix.SizeofNlMsghdr || size > len(b) {
				return nil, errSocketList
			}
			switch binary.NativeEndian.Uint16(b[4:]) {
			case unix.NLMSG_DONE:
				return out, nil
			case unix.NLMSG_ERROR:
				return nil, errSocketList
			case unix.SOCK_DIAG_BY_FAMILY:
				if size < unix.SizeofNlMsghdr+unixMsgLen {
					return nil, errSocketList
				}
				out = append(out, unixSocket(b[unix.SizeofNlMsghdr:size]))
			}
			b = b[min((size+3)&^3, len(b)):]
		}
	}
}

func unixSocket(m []byte) sock {
	s := sock{state: m[2], inode: binary.NativeEndian.Uint32(m[4:])}
	for a := m[unixMsgLen:]; len(a) >= 4; {
		size := int(binary.NativeEndian.Uint16(a))
		if size < 4 || size > len(a) {
			break
		}
		switch v := a[4:size]; binary.NativeEndian.Uint16(a[2:]) {
		case unixAttrName:
			s.name = unixPrefix + string(v)
		case unixAttrPeer:
			if len(v) >= 4 {
				s.peer = binary.NativeEndian.Uint32(v)
			}
		}
		a = a[min((size+3)&^3, len(a)):]
	}
	return s
}

func left() []Left {
	var out []Left
	for _, dir := range scopeDirs(namePrefix + "*" + nameSuffix) {
		name := filepath.Base(dir)
		mark, number, marked := strings.Cut(strings.TrimSuffix(strings.TrimPrefix(name, namePrefix), nameSuffix), "-")
		if !marked {
			mark, number = "", mark
		}
		first, err := strconv.Atoi(number)
		if err != nil || marked && mark != ownMark() {
			continue
		}
		pids := programsIn(dir)
		if len(pids) == 0 || slices.Contains(pids, first) {
			continue
		}
		raw, _ := os.ReadFile(filepath.Join(dir, "memory.current"))
		memory, _ := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 64)
		out = append(out, Left{Scope: name, Programs: len(pids), Names: namesOf(pids), Memory: memory})
	}
	return out
}
