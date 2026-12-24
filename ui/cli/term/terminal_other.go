//go:build !windows

package term

import "os"

func openTerminal() (input, screen *os.File, restore func(), err error) {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return os.Stdin, os.Stdin, func() {}, nil
	}
	return tty, tty, func() { _ = tty.Close() }, nil
}
