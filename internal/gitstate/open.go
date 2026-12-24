package gitstate

import (
	"io"
	"os"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

const smallFile = 64 << 10

// Open opens a file of a repository for reading. It opens a regular file only.
// A pipe or a device in its place is an error, so a read never waits.
func Open(path string) (*os.File, error) {
	if st, err := os.Stat(path); err != nil {
		return nil, err
	} else if !st.Mode().IsRegular() {
		return nil, errfmt.Errorf("%s is not a regular file", path)
	}
	f, err := os.OpenFile(path, os.O_RDONLY|openNoWait, 0) //nolint:gosec // the caller names a file of a repository
	if err != nil {
		return nil, err
	}
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		_ = f.Close()
		return nil, errfmt.Errorf("%s is not a regular file", path)
	}
	return f, nil
}

// ReadSmall reads at most 64 KiB of a regular file, as Open opens it.
func ReadSmall(path string) ([]byte, error) {
	f, err := Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return io.ReadAll(io.LimitReader(f, smallFile))
}
