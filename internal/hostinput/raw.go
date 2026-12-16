package hostinput

import (
	"os"

	"github.com/charmbracelet/x/term"
)

// Raw puts the terminal f in raw mode and returns the call that restores it.
// Bubble Tea does this itself for a terminal it reads, but it reads a Reader's
// pipe, so a caller that hands it File instead of a terminal it does not set
// up in another way must call Raw. Raw does nothing to a file that is not a
// terminal.
func Raw(f *os.File) (restore func()) {
	if f == nil || !term.IsTerminal(f.Fd()) {
		return func() {}
	}
	state, err := term.MakeRaw(f.Fd())
	if err != nil {
		return func() {}
	}
	return func() { _ = term.Restore(f.Fd(), state) }
}
