//go:build unix

package pathroot

import (
	"os"

	"golang.org/x/sys/unix"
)

func renameBetween(_ *os.Root, from, to string, src *os.Root, a string, dst *os.Root, b string) error {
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
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: err}
	}
	return nil
}
