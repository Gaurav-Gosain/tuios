//go:build darwin || dragonfly || freebsd || linux

package handover

import (
	"bufio"
	"io"
	"os"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/ttymode"
	"github.com/Gaurav-Gosain/tuios/internal/windowparent"
)

const (
	maxState = 256 << 20
	onlyLink = "link"
)

type link struct {
	f       *os.File
	answers chan byte
	gone    chan struct{}
}

func newLink(fd int) *link {
	unix.CloseOnExec(fd)
	_ = unix.SetNonblock(fd, true)
	return &link{f: os.NewFile(uintptr(fd), "link"), answers: make(chan byte, 4), gone: make(chan struct{})}
}

func (l *link) say(msg byte) { _, _ = l.f.Write([]byte{msg}) }

func (l *link) listen(quit func()) {
	defer close(l.gone)
	var b [1]byte
	for {
		if n, err := l.f.Read(b[:]); n == 0 || err != nil {
			return
		}
		if b[0] == windowparent.Quit {
			quit()
			continue
		}
		select {
		case l.answers <- b[0]:
		default:
		}
	}
}

func (l *link) await(limit time.Duration, stop <-chan struct{}) error {
	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case msg := <-l.answers:
		return answered(msg)
	case <-l.gone:
		select {
		case msg := <-l.answers:
			return answered(msg)
		default:
			return errGone
		}
	case <-timer.C:
		return errLate
	case <-stop:
		return errStopped
	}
}

func answered(msg byte) error {
	if msg == windowparent.Ready {
		return nil
	}
	return errGone
}

var here struct {
	sync.Mutex
	state   *State
	holding bool
	parent  *link
	quit    func()
}

// Take reads the state the window before this one passed, and is nil when
// there is none. From then on the terminal shows the last frame of that window
// until Ready, and this process ends when its parent does.
func Take(version int) *State {
	v := os.Getenv(windowparent.ChildEnv)
	if v == "" {
		return nil
	}
	_ = os.Unsetenv(windowparent.ChildEnv)
	here.Lock()
	defer here.Unlock()
	here.parent = newLink(windowparent.LinkFD)
	mode := ttymode.Get(os.Stdin)
	if v != onlyLink {
		unix.CloseOnExec(windowparent.StderrFD)
		st := readState(windowparent.StateFD)
		if st.Version != version {
			st.App = nil
		}
		here.state, here.holding, mode = st, true, st.Mode
	}
	go watchParent(here.parent, mode)
	return here.state
}

func readState(fd int) *State {
	st := &State{}
	_, from, err := windowparent.ReadHead(fd)
	if err != nil {
		return st
	}
	data, err := bufio.NewReader(io.NewSectionReader(os.Stderr, from, maxState)).ReadBytes('\n')
	if err != nil || jsonx.Unmarshal(data, st) != nil {
		return &State{}
	}
	return st
}

func watchParent(l *link, mode ttymode.Mode) {
	l.listen(func() {
		here.Lock()
		quit := here.quit
		here.Unlock()
		if quit != nil {
			quit()
		}
	})
	windowparent.GiveUp(mode)
}

// Taken is the state Take read, or nil.
func Taken() *State {
	here.Lock()
	defer here.Unlock()
	return here.state
}

// Holding reports whether the terminal still belongs to the window before this
// one, so nothing may be printed on it and nothing read from it.
func Holding() bool {
	here.Lock()
	defer here.Unlock()
	return here.holding
}

// Ready says that this process has drawn on the terminal and owns it. It does
// nothing the second time.
func Ready() {
	here.Lock()
	defer here.Unlock()
	if !here.holding {
		return
	}
	here.holding = false
	_ = dup(windowparent.StderrFD, windowparent.StateFD)
	_ = unix.Close(windowparent.StderrFD)
	here.parent.say(windowparent.Ready)
}

// OnQuit sets what ends the window when its parent is asked to end.
func OnQuit(fn func()) {
	here.Lock()
	here.quit = fn
	here.Unlock()
}

// KeepParent returns the variable that lets the program this process becomes
// go on with the same parent.
func KeepParent() []string {
	here.Lock()
	defer here.Unlock()
	if here.parent == nil {
		return nil
	}
	_, _ = unix.FcntlInt(uintptr(windowparent.LinkFD), unix.F_SETFD, 0)
	return []string{windowparent.ChildEnv + "=" + onlyLink}
}
