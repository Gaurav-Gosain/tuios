package hostinput

import (
	"errors"
	"io"
	"os"
	"time"

	"github.com/muesli/cancelreader"
	"golang.org/x/sys/unix"
)

type pollSource struct {
	f    *os.File
	wait *os.File
}

func openSource(f *os.File) (io.Reader, error) {
	s, err := newPollSource(f)
	if err != nil {
		return cancelreader.NewReader(f)
	}
	return s, nil
}

func newPollSource(f *os.File) (*pollSource, error) {
	fd, err := unix.EpollCreate1(unix.EPOLL_CLOEXEC)
	if err != nil {
		return nil, err
	}
	in := int(f.Fd())
	if err := unix.EpollCtl(fd, unix.EPOLL_CTL_ADD, in, &unix.EpollEvent{Events: unix.EPOLLIN, Fd: int32(in)}); err != nil {
		_ = unix.Close(fd)
		return nil, err
	}
	if err := unix.SetNonblock(fd, true); err != nil {
		_ = unix.Close(fd)
		return nil, err
	}
	wait := os.NewFile(uintptr(fd), "terminal input")
	if err := wait.SetReadDeadline(time.Time{}); err != nil {
		_ = wait.Close()
		return nil, err
	}
	return &pollSource{f: f, wait: wait}, nil
}

func (s *pollSource) Read(b []byte) (int, error) {
	c, err := s.wait.SyscallConn()
	if err != nil {
		return 0, err
	}
	var events [1]unix.EpollEvent
	var werr error
	err = c.Read(func(fd uintptr) bool {
		for {
			n, err := unix.EpollWait(int(fd), events[:], 0)
			if errors.Is(err, unix.EINTR) {
				continue
			}
			werr = err
			return n > 0 || err != nil
		}
	})
	if errors.Is(err, os.ErrDeadlineExceeded) || errors.Is(err, os.ErrClosed) {
		return 0, cancelreader.ErrCanceled
	}
	if err = errors.Join(err, werr); err != nil {
		return 0, err
	}
	return s.f.Read(b)
}

func (s *pollSource) Cancel() bool {
	return s.wait.SetReadDeadline(time.Unix(1, 0)) == nil
}

func (s *pollSource) Close() error { return s.wait.Close() }
