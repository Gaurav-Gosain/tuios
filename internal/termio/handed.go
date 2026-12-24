package termio

import (
	"bytes"

	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/ttymode"
)

// Handed is a terminal that still shows the last frame of the window before
// this one. It is in raw mode and on the alternate screen, so the person does
// not see the change.
type Handed struct {
	// Mode is the terminal's mode from before the first Screen took it.
	Mode ttymode.Mode
	// Clear goes out in front of the first frame, in the same update.
	Clear []byte
	// Drawn is called once the first frame is on its way to the terminal.
	Drawn func()
}

// Lend stops the Screen after the queued frames and leaves the terminal as it
// is, for a process that draws on it next. It returns the mode of the terminal
// from before the first Screen. It reports false when there is no terminal to
// lend.
func (s *Screen) Lend() (mode ttymode.Mode, ok bool) {
	if s.off() || s.last == nil || s.console == nil || s.saved == "" {
		return "", false
	}
	s.out.flush()
	s.lent = true
	return s.saved, true
}

// TakeBack undoes Lend. The next frame writes every mode and draws every cell.
func (s *Screen) TakeBack() {
	if s.closed || !s.lent {
		return
	}
	s.lent = false
	makeRaw(s.console)
	s.restore = s.restoreFirst
	s.handed = &Handed{}
	s.forget()
}

// Released reports whether another program has the terminal.
func (s *Screen) Released() bool { return s.released }

func (s *Screen) restoreFirst() {
	if s.console != nil && s.saved != "" {
		s.saved.Set(s.console)
	}
}

func (s *Screen) startHanded(h *Handed) {
	s.pre.WriteString(ansi.SetModeSynchronizedOutput)
	s.pre.Write(h.Clear)
}

func endHanded(out []byte) []byte {
	if bytes.HasSuffix(out, []byte(ansi.ResetModeSynchronizedOutput)) {
		return out
	}
	return append(out, ansi.ResetModeSynchronizedOutput...)
}
