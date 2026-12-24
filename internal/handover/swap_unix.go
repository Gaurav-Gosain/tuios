//go:build darwin || dragonfly || freebsd || linux

package handover

import (
	"os"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/ttymode"
	"github.com/Gaurav-Gosain/tuios/internal/windowparent"
)

// Possible reports whether a window can start its next build here.
const Possible = true

const (
	stopWait = 5 * time.Second
	maxSaid  = 4096
)

// Swap is one change of a window to another build.
type Swap struct {
	mu   sync.Mutex
	ran  bool
	stop chan struct{}
	done chan struct{}

	err  error
	bin  string
	mode ttymode.Mode
	pid  int
	link *link
}

// NewSwap returns a Swap that has not started.
func NewSwap() *Swap { return &Swap{stop: make(chan struct{}), done: make(chan struct{})} }

// Run starts argv on this terminal with st and waits until it has drawn its
// first frame. On an error the new build is gone, and the terminal is this
// process's again.
func (s *Swap) Run(argv, env []string, st *State, limit time.Duration) error {
	s.mu.Lock()
	if s.ran {
		s.mu.Unlock()
		return errStopped
	}
	s.ran = true
	s.mu.Unlock()
	defer close(s.done)
	s.bin, s.mode = argv[0], st.Mode
	s.err = s.run(argv, env, st, limit)
	return s.err
}

func (s *Swap) run(argv, env []string, st *State, limit time.Duration) error {
	f, err := os.CreateTemp("", "tuios-handover-")
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	if err := os.Remove(f.Name()); err != nil {
		return err
	}
	data, err := jsonx.Marshal(st)
	if err != nil {
		return err
	}
	data = append(append(windowparent.Head(argv), data...), '\n')
	if _, err := f.Write(data); err != nil {
		return err
	}
	here.Lock()
	parent := here.parent
	here.Unlock()
	if parent != nil {
		err = s.ask(parent, f, limit)
	} else {
		err = s.start(f, env, limit)
	}
	if err == nil {
		return nil
	}
	said := make([]byte, maxSaid)
	n, _ := f.ReadAt(said, int64(len(data)))
	if text := strings.TrimSpace(string(said[:n])); text != "" {
		return errfmt.Errorf("%w: %s", err, text)
	}
	return err
}

func (s *Swap) start(f *os.File, env []string, limit time.Duration) error {
	pid, fd, err := windowparent.Spawn(int(f.Fd()), env)
	if err != nil {
		return err
	}
	l := newLink(fd)
	go l.listen(func() {})
	if err := l.await(limit, s.stop); err != nil {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		for {
			if _, werr := syscall.Wait4(pid, nil, 0, nil); werr != syscall.EINTR {
				break
			}
		}
		_ = l.f.Close()
		return err
	}
	s.pid, s.link = pid, l
	return nil
}

func (s *Swap) ask(parent *link, f *os.File, limit time.Duration) error {
	if err := unix.Sendmsg(windowparent.LinkFD, []byte{windowparent.Start}, unix.UnixRights(int(f.Fd())), nil, 0); err != nil {
		return err
	}
	err := parent.await(limit, s.stop)
	if err == errLate || err == errStopped {
		parent.say(windowparent.Stop)
		if parent.await(stopWait, nil) == nil {
			return nil
		}
	}
	return err
}

// End stops a change that has not finished, and reports whether the new build
// has the terminal. If so, only Finish is left to do.
func (s *Swap) End() bool {
	s.mu.Lock()
	ran := s.ran
	s.ran = true
	s.mu.Unlock()
	if !ran {
		return false
	}
	select {
	case <-s.done:
	default:
		close(s.stop)
		<-s.done
	}
	return s.err == nil
}

// Finish turns the first process of a window into the parent of the new one,
// and does not return then. A window that has a parent just ends.
func (s *Swap) Finish(env []string) {
	if s.link != nil {
		windowparent.Become(s.bin, s.pid, int(s.link.f.Fd()), s.mode, env)
	}
}
