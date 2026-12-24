//go:build darwin || dragonfly || freebsd || linux

// Package windowparent is the process that waits for a window of tuios after
// an upgrade. The first process of a window starts the new build as its child
// and becomes this one, so the shell that started the window sleeps until the
// window ends. There is one of them, however many upgrades a window follows:
// a window that has such a parent asks it to start the next build.
//
// It works in init, before the other packages of the binary start, so it stays
// small. It imports little for the same reason.
package windowparent

import (
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Gaurav-Gosain/tuios/internal/ttymode"
)

const (
	// Env makes tuios wait for a window: the process of the window, the
	// descriptor of the link to it, and the mode of the terminal from before.
	Env = "TUIOS_WINDOW_PARENT"
	// ChildEnv tells a window that StateFD, LinkFD and StderrFD are open.
	ChildEnv = "TUIOS_HANDOVER"
	arg      = "__window-parent"
)

// The descriptors a new window starts with. Its standard error is the end of
// the state file until it has the terminal, so nothing it prints shows.
const (
	StateFD  = 2
	LinkFD   = 3
	StderrFD = 4
)

// The messages on a link, one byte each. A window sends Ready, Start with the
// state file, and Stop. The answer to Start is Ready or Failed. Quit asks the
// window to end.
const (
	Ready  = 'k'
	Start  = 's'
	Stop   = 'x'
	Failed = 'f'
	Quit   = 'q'
)

const (
	headDigits = 8
	lostCode   = 129
	quitWait   = 5 * time.Second
	typedQuiet = 50 * time.Millisecond
	typedMax   = 2 * time.Second
)

func init() {
	v, ok := os.LookupEnv(Env)
	if !ok {
		return
	}
	_ = os.Unsetenv(Env)
	f := strings.SplitN(v, ":", 3)
	if len(f) != 3 {
		os.Exit(1)
	}
	pid, _ := strconv.Atoi(f[0])
	link, _ := strconv.Atoi(f[1])
	os.Exit(wait(pid, link, ttymode.Mode(f[2])))
}

// Become turns this process into the parent of the window pid. It does not
// return.
func Become(bin string, pid, link int, mode ttymode.Mode, env []string) {
	_ = unix.SetNonblock(link, false)
	if _, err := unix.FcntlInt(uintptr(link), unix.F_SETFD, 0); err == nil {
		v := Env + "=" + strconv.Itoa(pid) + ":" + strconv.Itoa(link) + ":" + string(mode)
		_ = syscall.Exec(bin, []string{os.Args[0], arg}, append(env, v))
	}
	unix.CloseOnExec(link)
	os.Exit(wait(pid, link, mode))
}

// GiveUp ends a window whose parent was killed, and puts the terminal back. It
// does not return. The shell runs at the same time, so the mode comes first,
// and only while the shell has not taken the terminal.
func GiveUp(mode ttymode.Mode) {
	signal.Ignore(syscall.SIGTTOU)
	if mode != "" {
		if group, err := unix.IoctlGetInt(0, unix.TIOCGPGRP); err == nil && group == unix.Getpgrp() {
			mode.SetAndDrop(os.Stdin)
		}
		_, _ = os.Stdout.WriteString(ttymode.Forced)
	}
	os.Exit(lostCode)
}

// Head is what a state file starts with: the command that Spawn runs.
func Head(argv []string) []byte {
	s := strings.Join(argv, "\x00")
	n := strconv.Itoa(len(s))
	return []byte(strings.Repeat("0", max(headDigits-len(n), 0)) + n + s)
}

// ReadHead returns the command at the start of a state file, and the length of
// that part.
func ReadHead(fd int) (argv []string, size int64, err error) {
	var n [headDigits]byte
	if _, err := unix.Pread(fd, n[:], 0); err != nil {
		return nil, 0, err
	}
	l, err := strconv.Atoi(string(n[:]))
	if err != nil || l <= 0 {
		return nil, 0, syscall.EINVAL
	}
	b := make([]byte, l)
	if got, err := unix.Pread(fd, b, headDigits); err != nil || got != l {
		return nil, 0, syscall.EINVAL
	}
	return strings.Split(string(b), "\x00"), int64(headDigits + l), nil
}

// Spawn starts the window that the state file names, on this terminal and in
// this process group. link is this end of the link to it.
func Spawn(state int, env []string) (pid, link int, err error) {
	argv, _, err := ReadHead(state)
	if err != nil {
		return 0, 0, err
	}
	syscall.ForkLock.RLock()
	pair, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	if err == nil {
		unix.CloseOnExec(pair[0])
		unix.CloseOnExec(pair[1])
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = unix.Close(pair[1]) }()
	//tuios:allow-exec the binary the local daemon was upgraded to, checked before by the window that asks
	pid, err = syscall.ForkExec(argv[0], argv, &syscall.ProcAttr{
		Env:   append(env, ChildEnv+"=state"),
		Files: []uintptr{0, 1, uintptr(state), uintptr(pair[1]), 2},
	})
	if err != nil {
		_ = unix.Close(pair[0])
		return 0, 0, err
	}
	return pid, pair[0], nil
}

type window struct{ pid, link int }

type event struct {
	from   *window
	msg    byte
	gone   bool
	state  int
	pid    int
	status syscall.WaitStatus
}

func wait(pid, link int, mode ttymode.Mode) int {
	events, sigs := make(chan event), make(chan os.Signal, 4)
	now, next := &window{pid, link}, (*window)(nil)
	signal.Notify(sigs, syscall.SIGHUP, syscall.SIGINT, syscall.SIGQUIT, syscall.SIGTERM, syscall.SIGTSTP, syscall.SIGTTIN, syscall.SIGTTOU)
	go reap(events)
	go now.listen(events)
	var late <-chan time.Time
	var ended *syscall.WaitStatus
	for {
		select {
		case s := <-sigs:
			switch {
			case s == syscall.SIGTSTP || s == syscall.SIGTTIN || s == syscall.SIGTTOU:
			case late != nil:
				_ = syscall.Kill(now.pid, syscall.SIGKILL)
			default:
				if !now.say(Quit) {
					_ = syscall.Kill(now.pid, syscall.SIGTERM)
				}
				late = time.After(quitWait)
			}
		case <-late:
			_ = syscall.Kill(now.pid, syscall.SIGKILL)
		case e := <-events:
			switch {
			case e.gone && e.from == nil:
				return finish(1<<8, mode)
			case e.gone && e.from != now && e.from != next:
				_ = unix.Close(e.from.link)
			case e.pid == now.pid && e.status.Stopped():
				_ = syscall.Kill(os.Getpid(), syscall.SIGSTOP)
				_ = syscall.Kill(now.pid, syscall.SIGCONT)
			case e.pid == now.pid:
				if next == nil {
					return finish(e.status, mode)
				}
				ended = &e.status
				_ = syscall.Kill(next.pid, syscall.SIGKILL)
			case next != nil && e.pid == next.pid && !e.status.Stopped():
				if ended != nil {
					return finish(*ended, mode)
				}
				next = nil
				now.say(Failed)
			case e.msg == Start && e.from == now && next == nil:
				p, l, err := Spawn(e.state, os.Environ())
				if err != nil {
					_, _ = unix.Write(e.state, []byte(err.Error()))
					now.say(Failed)
				} else {
					next = &window{p, l}
					go next.listen(events)
				}
				_ = unix.Close(e.state)
			case e.msg == Stop && e.from == now && next != nil:
				_ = syscall.Kill(next.pid, syscall.SIGKILL)
			case e.msg == Ready && e.from == next && next != nil && ended == nil:
				now.say(Ready)
				now, next = next, nil
			}
		}
	}
}

func dropTyped() {
	var b [4096]byte
	for end := time.Now().Add(typedMax); time.Now().Before(end); {
		var in unix.FdSet
		in.Set(0)
		quiet := unix.NsecToTimeval(int64(typedQuiet))
		n, err := unix.Select(1, &in, nil, nil, &quiet)
		if err == unix.EINTR {
			continue
		}
		if n <= 0 {
			return
		}
		if n, err := unix.Read(0, b[:]); n <= 0 && err != unix.EINTR && err != unix.EAGAIN {
			return
		}
	}
}

func finish(status syscall.WaitStatus, mode ttymode.Mode) int {
	signal.Ignore(syscall.SIGTTOU, syscall.SIGTTIN, syscall.SIGHUP)
	if mode != "" && (status.Signaled() || !mode.Alike(ttymode.Get(os.Stdin))) {
		_, _ = os.Stdout.WriteString(ttymode.Forced)
		dropTyped()
		mode.SetAndDrop(os.Stdin)
	}
	if status.Signaled() {
		_, _ = os.Stderr.WriteString("The window of tuios was stopped (" + status.Signal().String() + "). Your programs keep running. Start tuios again to see them.\n")
		return 128 + int(status.Signal())
	}
	return status.ExitStatus()
}

func reap(events chan<- event) {
	for {
		var st syscall.WaitStatus
		pid, err := syscall.Wait4(-1, &st, syscall.WUNTRACED, nil)
		switch err {
		case nil:
			events <- event{pid: pid, status: st}
		case syscall.EINTR:
		default:
			events <- event{gone: true}
			return
		}
	}
}

func (w *window) say(msg byte) bool {
	_, err := unix.Write(w.link, []byte{msg})
	return err == nil
}

func (w *window) listen(events chan<- event) {
	for {
		var b [1]byte
		oob := make([]byte, unix.CmsgSpace(4))
		n, oobn, _, _, err := unix.Recvmsg(w.link, b[:], oob, 0)
		if err == unix.EINTR {
			continue
		}
		if err != nil || n == 0 {
			events <- event{from: w, gone: true}
			return
		}
		e := event{from: w, msg: b[0]}
		if msgs, err := unix.ParseSocketControlMessage(oob[:oobn]); err == nil && len(msgs) > 0 {
			if fds, err := unix.ParseUnixRights(&msgs[0]); err == nil && len(fds) > 0 {
				e.state = fds[0]
				unix.CloseOnExec(e.state)
			}
		}
		events <- e
	}
}
