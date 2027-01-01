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

	"github.com/Gaurav-Gosain/tuios/internal/testknob"
)

const (
	cgroupRoot = "/sys/fs/cgroup"
	restWait   = 3 * time.Second
	restStep   = 200 * time.Millisecond
	restWatch  = 10 * time.Minute
	restLooks  = 5
	restNote   = "user.tuios_rest"
	restUntil  = "until "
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

func endRest(pid int, keep string, sessions func(string) (int, error), logf func(string, ...any)) func() {
	if _, ok := serviceSlice(); !ok {
		return func() {}
	}
	name := Name(pid)
	if has := filepath.Base(cgroupOf(pid)); isScopeOf(has, pid) {
		name = has
	}
	if keep != "" {
		for _, dir := range scopeDirs(name) {
			noteRest(dir, keep)
		}
		return func() {}
	}
	return func() {
		dir := ""
		for end := time.Now().Add(restWait); ; time.Sleep(restStep) {
			dirs := scopeDirs(name)
			if len(dirs) != 1 || len(programsIn(dirs[0])) == 0 {
				return
			}
			if dir = dirs[0]; time.Now().After(end) {
				break
			}
		}
		watch := cmp.Or(testknob.Millis("rest_watch_ms"), restWatch)
		noteRest(dir, restUntil+strconv.FormatInt(time.Now().Add(watch+restWait).Unix(), 10))
		var before map[int]uint64
		for look := range restLooks + 1 {
			if look > 0 {
				time.Sleep(watch / restLooks)
			}
			pids := programsIn(dir)
			if len(pids) == 0 || slices.Contains(pids, pid) || slices.Contains(pids, os.Getpid()) {
				return
			}
			why, now := keepFor(pids, before, sessions)
			count, names := len(pids), strings.Join(namesOf(pids), ", ")
			if why != "" {
				noteRest(dir, why)
				logf("%d programs of a closed pane still run in %s (%s). tuios leaves them: %s", count, name, names, why)
				return
			}
			if before = now; look < restLooks {
				continue
			}
			e := &enc{}
			e.str(name)
			e.str("replace")
			if err := managerCall("StopUnit", "ss", e.b); err != nil {
				noteRest(dir, "systemd did not stop them")
				logf("%d programs of a closed pane still run in %s (%s). systemd did not stop them: %v", count, name, names, err)
				return
			}
			logf("Stopped %d programs that a closed pane left in %s (%s)", count, name, names)
		}
	}
}

func noteRest(dir, why string) { _ = unix.Setxattr(dir, restNote, []byte(why), 0) }

func restReason(dir string) string {
	buf := make([]byte, 1024)
	n, err := unix.Getxattr(dir, restNote, buf)
	if err != nil || n <= 0 {
		return "tuios has no record of the reason"
	}
	until, watching := strings.CutPrefix(string(buf[:n]), restUntil)
	if !watching {
		return until
	}
	sec, _ := strconv.ParseInt(until, 10, 64)
	if end := time.Unix(sec, 0); time.Now().Before(end) {
		return "tuios watches them until " + end.Format("15:04") + " and then stops them if they are idle"
	}
	return "tuios restarted or had an upgrade while it watched them"
}

func keepFor(pids []int, before map[int]uint64, sessions func(string) (int, error)) (string, map[int]uint64) {
	held, err := socketsOf(pids)
	var socks []sock
	if err == nil {
		socks, err = allSockets()
	}
	var now map[int]uint64
	if err == nil {
		now, err = runTimes(pids)
	}
	if err != nil {
		return "tuios cannot tell what they do: " + err.Error(), nil
	}
	why, empty := daemonsIn(pids, socks, held, sessions)
	if why == "" {
		why = waitsFor(socks, held, empty)
	}
	for pid, ran := range now {
		if why == "" && before != nil && !empty[pid] && before[pid] != ran {
			why = "one of them still works"
		}
	}
	return why, now
}

func daemonsIn(pids []int, socks []sock, held map[uint32]int, sessions func(string) (int, error)) (string, map[int]bool) {
	empty := map[int]bool{}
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
			return "a tuios daemon among them does not answer", nil
		}
		if n > 0 {
			return "a tuios daemon among them has sessions", nil
		}
		empty[pid] = true
	}
	for _, pid := range pids {
		raw, _ := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
		args := strings.Split(string(raw), "\x00")
		if slices.Contains(args, "restart-server") || slices.Contains(args, "daemon") && !empty[pid] {
			return "one of them starts or runs a daemon", nil
		}
	}
	return "", empty
}

func runTimes(pids []int) (map[int]uint64, error) {
	out := map[int]uint64{}
	for _, pid := range pids {
		tasks, _ := filepath.Glob("/proc/" + strconv.Itoa(pid) + "/task/*/schedstat")
		for _, task := range tasks {
			raw, err := os.ReadFile(task)
			if err != nil && !gone(err) {
				return nil, err
			}
			ran, _, _ := strings.Cut(string(raw), " ")
			n, _ := strconv.ParseUint(ran, 10, 64)
			out[pid] += n
		}
		if out[pid] == 0 && cgroupOf(pid) != "" {
			return nil, errors.New("the kernel does not say how long they ran")
		}
	}
	return out, nil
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
	for table, prefix := range map[string]string{"tcp": tcpPrefix, "tcp6": tcpPrefix, "udp": udpPrefix, "udp6": udpPrefix} {
		raw, err := os.ReadFile("/proc/net/" + table)
		if err != nil && !gone(err) {
			return nil, err
		}
		socks = append(socks, netSockets(string(raw), prefix)...)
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
	tcpPrefix  = "TCP port "
	udpPrefix  = "UDP port "
)

func waitsFor(socks []sock, held map[uint32]int, empty map[int]bool) string {
	for _, s := range socks {
		pid := held[s.inode]
		if pid == 0 {
			continue
		}
		path, local := strings.CutPrefix(s.name, unixPrefix)
		switch {
		case !local && s.state == sockListen:
			return "one of them listens on " + s.name
		case !local:
			return "one of them has an open network connection"
		case s.state == sockListen && !empty[pid]:
			return "one of them listens on the socket " + strings.ReplaceAll(strings.TrimRight(path, "\x00"), "\x00", "@")
		case s.state == sockOpen && s.peer != 0 && held[s.peer] == 0:
			return "one of them is connected to a program outside the pane"
		}
	}
	return ""
}

func netSockets(table, prefix string) []sock {
	states := map[string]uint8{"01": sockOpen, "02": sockOpen, "0A": sockListen}
	if prefix == udpPrefix {
		states = map[string]uint8{"01": sockOpen, "07": sockListen}
	}
	var out []sock
	for line := range strings.Lines(table) {
		f := strings.Fields(line)
		if len(f) < 10 || states[f[3]] == 0 {
			continue
		}
		_, near, _ := strings.Cut(f[1], ":")
		port, err := strconv.ParseUint(near, 16, 16)
		inode, err2 := strconv.ParseUint(f[9], 10, 32)
		if err == nil && err2 == nil {
			out = append(out, sock{inode: uint32(inode), state: states[f[3]], name: prefix + strconv.FormatUint(port, 10)})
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
	s := sock{state: m[2], inode: binary.NativeEndian.Uint32(m[4:]), name: unixPrefix}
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
		out = append(out, Left{Scope: name, Programs: len(pids), Names: namesOf(pids), Memory: memory, Reason: restReason(dir)})
	}
	return out
}
