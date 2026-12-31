//go:build unix

package pathroot

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// RenameAcross moves a, a name in the open folder src, to the name b in the
// open folder dst. The two folders need no common root. It follows no link in
// a or b.
func RenameAcross(src *os.Root, a string, dst *os.Root, b string) error {
	sf, err := src.Open(".")
	if err != nil {
		return err
	}
	defer func() { _ = sf.Close() }()
	df, err := dst.Open(".")
	if err != nil {
		return err
	}
	defer func() { _ = df.Close() }()
	if err := unix.Renameat(int(sf.Fd()), a, int(df.Fd()), b); err != nil {
		return &os.LinkError{Op: "rename", Old: filepath.Join(src.Name(), a), New: filepath.Join(dst.Name(), b), Err: err}
	}
	return nil
}

// PublishAcross installs a file only if the destination name is free.
func PublishAcross(src *os.Root, a string, dst *os.Root, b string) error {
	sf, err := src.Open(".")
	if err != nil {
		return err
	}
	defer func() { _ = sf.Close() }()
	df, err := dst.Open(".")
	if err != nil {
		return err
	}
	defer func() { _ = df.Close() }()
	if err := unix.Linkat(int(sf.Fd()), a, int(df.Fd()), b, 0); err != nil {
		return err
	}
	return src.Remove(a)
}
