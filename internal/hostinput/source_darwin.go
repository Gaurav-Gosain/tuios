package hostinput

import (
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/muesli/cancelreader"
	"golang.org/x/sys/unix"
)

type ttySource struct{ f *os.File }

func openSource(f *os.File) (io.Reader, error) {
	s, err := newTTYSource(f)
	if err != nil {
		return cancelreader.NewReader(f)
	}
	return s, nil
}

func newTTYSource(f *os.File) (*ttySource, error) {
	var has, got unix.Stat_t
	if err := unix.Fstat(int(f.Fd()), &has); err != nil {
		return nil, err
	}
	if has.Mode&unix.S_IFMT != unix.S_IFCHR {
		return nil, errors.New("not a terminal")
	}
	path := fmt.Sprintf("/dev/ttys%03d", unix.Minor(uint64(uint32(has.Rdev))))
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	if err := unix.Fstat(fd, &got); err != nil || got.Rdev != has.Rdev || got.Mode&unix.S_IFMT != unix.S_IFCHR {
		_ = unix.Close(fd)
		return nil, errors.New("another terminal")
	}
	own := os.NewFile(uintptr(fd), path)
	if err := own.SetReadDeadline(time.Time{}); err != nil {
		_ = own.Close()
		return nil, err
	}
	return &ttySource{f: own}, nil
}

func (s *ttySource) Read(b []byte) (int, error) {
	n, err := s.f.Read(b)
	if errors.Is(err, os.ErrDeadlineExceeded) || errors.Is(err, os.ErrClosed) {
		return n, cancelreader.ErrCanceled
	}
	return n, err
}

func (s *ttySource) Cancel() bool {
	return s.f.SetReadDeadline(time.Unix(1, 0)) == nil
}

func (s *ttySource) Close() error { return s.f.Close() }
