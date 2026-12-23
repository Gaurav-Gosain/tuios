// Package handover passes a window from one tuios process to the build that
// replaces it: the terminal as it stands, and what the window held that no
// daemon keeps. The state goes over an open file with no name, so a draft does
// not stay on the disk.
package handover

import (
	"encoding/json"
	"io"
	"log"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/termio"
)

// Env names the descriptor that holds the State, for the process that starts.
const Env = "TUIOS_HANDOVER"

const maxState = 256 << 20

// State is what one process passes to the next.
type State struct {
	Version int `json:"version"`
	// Screen is the terminal, nil when the first process gave it back.
	Screen *termio.Handed `json:"screen,omitempty"`
	// Return is the session of this machine to open when the host of the
	// session shown does not answer.
	Return string `json:"return,omitempty"`
	// App is the client's own state. See app.OS.HandoverState.
	App json.RawMessage `json:"app,omitempty"`
}

var held struct {
	sync.Mutex
	state   *State
	holding bool
	signals chan os.Signal
}

// Take reads the state the process before this one left, and is nil when
// there is none. Until Adopt, a signal and GiveBack put the terminal back.
func Take(version int) *State {
	v := os.Getenv(Env)
	if v == "" {
		return nil
	}
	_ = os.Unsetenv(Env)
	fd, err := strconv.Atoi(v)
	if err != nil || fd < 3 {
		return nil
	}
	f := os.NewFile(uintptr(fd), "handover")
	if f == nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(f, maxState))
	if err != nil {
		return nil
	}
	var st State
	if jsonx.Unmarshal(data, &st) != nil {
		return nil
	}
	if st.Version != version {
		st.App = nil
	}
	held.Lock()
	defer held.Unlock()
	held.state = &st
	if st.Screen != nil {
		held.holding = true
		log.SetOutput(io.Discard)
		held.signals = make(chan os.Signal, 1)
		signal.Notify(held.signals, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
		go watch(held.signals)
	}
	return &st
}

func watch(sigs chan os.Signal) {
	sig, ok := <-sigs
	if !ok {
		return
	}
	GiveBack()
	code := 1
	if n, ok := sig.(syscall.Signal); ok {
		code = 128 + int(n)
	}
	os.Exit(code)
}

// Taken is the state Take read, or nil.
func Taken() *State {
	held.Lock()
	defer held.Unlock()
	return held.state
}

// Holding reports whether the terminal still shows the last frame of the
// process before this one, so nothing may be printed on it.
func Holding() bool {
	held.Lock()
	defer held.Unlock()
	return held.holding
}

func release() *termio.Handed {
	held.Lock()
	defer held.Unlock()
	if !held.holding {
		return nil
	}
	held.holding = false
	signal.Stop(held.signals)
	close(held.signals)
	log.SetOutput(os.Stderr)
	return held.state.Screen
}

// Adopt gives the terminal to the caller, which puts it back from now on. It
// is nil when there is none to give.
func Adopt() *termio.Handed { return release() }

// GiveBack puts the terminal back for the shell when no Screen took it. It
// does nothing the second time.
func GiveBack() { Return(release()) }

// Return puts h back for the shell.
func Return(h *termio.Handed) {
	if h == nil {
		return
	}
	h.GiveBack(func(b []byte) { _, _ = os.Stdout.Write(b) })
	terminal.ResetTerminal()
}
