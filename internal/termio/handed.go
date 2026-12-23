package termio

import (
	"bytes"
	"encoding/json"

	"github.com/charmbracelet/x/ansi"
)

// Handed is a terminal one Screen gave to the Screen of the process that runs
// next. The terminal stays in raw mode and on the alternate screen, with the
// last frame shown, so the person does not see the change.
type Handed struct {
	// Saved is the terminal's mode from before the first Screen took it, in
	// the form saveMode wrote.
	Saved json.RawMessage `json:"saved,omitempty"`
	// Leave puts back what the last frame's modes changed and leaves the
	// alternate screen.
	Leave []byte `json:"leave"`
	// Clear goes out in front of the first frame, in the same update.
	Clear []byte `json:"clear,omitempty"`
}

// GiveBack puts the terminal back as it was before the first Screen, for a
// process that ends with no Screen of its own. write sends bytes to it.
func (h *Handed) GiveBack(write func([]byte)) {
	write(h.Leave)
	restoreMode(h.Saved)
}

// HandOver stops the Screen after the queued frames and leaves the terminal
// as it is. It is nil when the Screen has drawn nothing or does not have the
// terminal, and the caller then closes it as usual.
func (s *Screen) HandOver() *Handed {
	if s.closed || s.released || s.last == nil || s.console == nil || len(s.saved) == 0 {
		return nil
	}
	s.closed = true
	s.out.stop()
	return &Handed{Saved: s.saved, Leave: s.leave()}
}

// Released reports whether another program has the terminal.
func (s *Screen) Released() bool { return s.released }

// RestoreConsole puts the terminal's mode back as it was before the first
// Screen took it, for an exit that cannot wait for Close.
func (s *Screen) RestoreConsole() { restoreMode(s.saved) }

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
