//go:build unix

package agent

import (
	"fmt"
	"os"
	"syscall"
)

func private(dir string) error {
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	switch {
	case !fi.IsDir():
		return fmt.Errorf("%s is not a directory", dir)
	case !ok || int(st.Uid) != os.Getuid():
		return fmt.Errorf("%s belongs to another user: use a directory of your own", dir)
	case fi.Mode().Perm()&0o077 != 0:
		return fmt.Errorf("others can open %s (mode %o): set it to 700", dir, fi.Mode().Perm())
	}
	return nil
}
