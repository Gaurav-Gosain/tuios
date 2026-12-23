//go:build darwin || dragonfly || freebsd || linux || solaris || aix

package termio

import (
	"encoding/json"
	"os"

	"github.com/charmbracelet/x/term"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

func saveMode(f *os.File) json.RawMessage {
	if f == nil || !term.IsTerminal(f.Fd()) {
		return nil
	}
	st, err := term.GetState(f.Fd())
	if err != nil {
		return nil
	}
	data, err := jsonx.Marshal(st.Termios)
	if err != nil {
		return nil
	}
	return data
}

func restoreMode(saved json.RawMessage) {
	if len(saved) == 0 {
		return
	}
	var st term.State
	if jsonx.Unmarshal(saved, &st.Termios) != nil {
		return
	}
	_ = term.Restore(os.Stdin.Fd(), &st)
}
