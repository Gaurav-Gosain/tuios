// Package handover passes a window from one tuios process to the build that
// replaces it.
//
// The window keeps its terminal, its state and its connection, and starts the
// new build as a child on the same terminal. The new build draws its first
// frame and says that it is ready. Only then does the old process stop: see
// windowparent. When the new build ends, hangs or says nothing in time, the
// window goes on as it was.
//
// The state goes over an open file with no name, so a draft does not stay on
// the disk.
package handover

import (
	"encoding/json"
	"errors"

	"github.com/Gaurav-Gosain/tuios/internal/ttymode"
)

// State is what a window passes to the next build.
type State struct {
	Version int `json:"version"`
	// App is the client's own state. See app.OS.WindowState.
	App json.RawMessage `json:"app,omitempty"`
	// Keys is what the person typed and the window did not decode, such as the
	// first half of a character.
	Keys []byte `json:"keys,omitempty"`
	// Mode is the mode of the terminal from before tuios took it.
	Mode ttymode.Mode `json:"mode,omitempty"`
	// Clear goes out in front of the first frame, in the same update.
	Clear []byte `json:"clear,omitempty"`
}

var (
	errStopped = errors.New("the window ended first")
	errLate    = errors.New("it did not open the window in time")
	errGone    = errors.New("it ended before it opened the window")
)
