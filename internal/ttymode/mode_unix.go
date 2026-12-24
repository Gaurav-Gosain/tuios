//go:build darwin || dragonfly || freebsd || linux

package ttymode

import (
	"encoding/hex"
	"os"
	"unsafe"

	"golang.org/x/sys/unix"
)

const rawBits = unix.ICANON | unix.ECHO | unix.ISIG | unix.IEXTEN

// Mode is the mode of a terminal, in a form that another process of this
// machine can set again. It is empty for a file that is no terminal.
type Mode string

// Get reads the mode of f.
func Get(f *os.File) Mode {
	if f == nil {
		return ""
	}
	t, err := unix.IoctlGetTermios(int(f.Fd()), getMode)
	if err != nil {
		return ""
	}
	return Mode(hex.EncodeToString(unsafe.Slice((*byte)(unsafe.Pointer(t)), unsafe.Sizeof(*t))))
}

func (m Mode) termios() *unix.Termios {
	b, err := hex.DecodeString(string(m))
	var t unix.Termios
	if err != nil || len(b) != int(unsafe.Sizeof(t)) {
		return nil
	}
	copy(unsafe.Slice((*byte)(unsafe.Pointer(&t)), len(b)), b)
	return &t
}

// Set puts f in the mode m.
func (m Mode) Set(f *os.File) { m.set(f, setMode) }

// SetAndDrop puts f in the mode m and drops the input that waits.
func (m Mode) SetAndDrop(f *os.File) { m.set(f, setModeDrop) }

func (m Mode) set(f *os.File, how uint) {
	if t := m.termios(); t != nil {
		_ = unix.IoctlSetTermios(int(f.Fd()), how, t)
	}
}

// Alike reports whether both modes treat keys and lines the same way.
func (m Mode) Alike(o Mode) bool {
	a, b := m.termios(), o.termios()
	if a == nil || b == nil {
		return m == o
	}
	return a.Lflag&rawBits == b.Lflag&rawBits && a.Oflag&unix.OPOST == b.Oflag&unix.OPOST
}
