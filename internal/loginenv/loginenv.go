// Package loginenv captures the environment of the person's interactive
// login shell. A daemon that a service manager started has the manager's
// bare environment: the PATH a person sets in .zshrc or .bashrc is not in
// it. The daemon captures the shell's environment once and gives it to the
// programs it starts that are not shells. Shell panes read their own
// startup files and do not use it.
package loginenv

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// CaptureEnv is set to 1 in the shell that tuios runs for the capture, so
// a startup file can skip slow work.
const CaptureEnv = "TUIOS_ENV_CAPTURE"

const (
	firstLimit  = 3 * time.Second
	secondLimit = 10 * time.Second
	maxOutput   = 1 << 20
)

var state struct {
	mu      sync.Mutex
	shell   string
	running chan struct{}
	env     []string
	tries   int
	dropped map[string]bool
}

// Start begins the capture in the background with shell. A second call
// does nothing.
func Start(shell string) {
	if shell == "" || !filepath.IsAbs(shell) || !supported {
		return
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.shell != "" {
		return
	}
	state.shell = shell
	startLocked(firstLimit)
}

func startLocked(limit time.Duration) {
	state.tries++
	done := make(chan struct{})
	state.running = done
	shell := state.shell
	go func() {
		env, err := Capture(shell, limit)
		state.mu.Lock()
		if err == nil {
			state.env = env
		}
		state.running = nil
		state.mu.Unlock()
		close(done)
	}()
}

// Environ returns the daemon's environment with the captured variables
// added. It waits for a capture that still runs, up to its time limit. A
// first capture that failed is tried once more in the background, with a
// longer limit, and this call does not wait for it. Without a capture it
// is os.Environ().
func Environ() []string {
	state.mu.Lock()
	done := state.running
	state.mu.Unlock()
	if done != nil {
		<-done
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.env == nil {
		if state.shell != "" && state.running == nil && state.tries == 1 {
			startLocked(secondLimit)
		}
		return os.Environ()
	}
	return slices.DeleteFunc(Merge(os.Environ(), state.env), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return state.dropped[name]
	})
}

// Drop removes the variables names from the environment of this process, and
// from what Environ adds to it. Every program this process starts later, and
// the binary it runs next, is without them. It returns the names that were set.
// The value of a dropped name is gone until the process starts again.
func Drop(names []string) []string {
	state.mu.Lock()
	defer state.mu.Unlock()
	state.dropped = make(map[string]bool, len(names))
	var had []string
	for _, name := range names {
		state.dropped[name] = true
		if _, ok := os.LookupEnv(name); ok && os.Unsetenv(name) == nil {
			had = append(had, name)
		}
	}
	return had
}

// Active reports whether a capture was started for this process.
func Active() bool {
	state.mu.Lock()
	defer state.mu.Unlock()
	return state.shell != ""
}

func kept(name string) bool {
	switch name {
	case "PWD", "OLDPWD", "SHLVL", "_", "TERM", "COLORTERM", "COLUMNS", "LINES", "PS1", "PS2", "PS4",
		"DISPLAY", "WAYLAND_DISPLAY", "XAUTHORITY", "SSH_AUTH_SOCK", "TMUX", "TMUX_PANE", "STY",
		"ZDOTDIR", "BASH_ENV", "ENV", "PROMPT_COMMAND", "SHELLOPTS", "BASHOPTS",
		"LD_PRELOAD", "LD_LIBRARY_PATH", "LD_AUDIT", "XDG_CONFIG_HOME", CaptureEnv:
		return true
	}
	return strings.HasPrefix(name, "TUIOS_") || strings.HasPrefix(name, "HERDR_") || strings.HasPrefix(name, "DYLD_") ||
		strings.HasPrefix(name, "TERM_")
}

// Merge adds to base each captured variable that base does not set, and
// takes PATH from the capture. Variables that say where the process runs
// (the terminal, the display, tuios's own) and the names that change how a
// program loads code stay as base has them.
func Merge(base, captured []string) []string {
	out := slices.Clone(base)
	have := make(map[string]int, len(out))
	for i, kv := range out {
		k, _, _ := strings.Cut(kv, "=")
		have[k] = i
	}
	for _, kv := range captured {
		k, _, ok := strings.Cut(kv, "=")
		if !ok || k == "" || kept(k) {
			continue
		}
		if i, ok := have[k]; ok {
			if k == "PATH" {
				out[i] = kv
			}
			continue
		}
		have[k] = len(out)
		out = append(out, kv)
	}
	return out
}

// LookPath finds a program the way exec.LookPath does, on the PATH of
// Environ.
func LookPath(name string) (string, error) {
	if strings.ContainsRune(name, filepath.Separator) || !Active() {
		return exec.LookPath(name)
	}
	path := ""
	for _, kv := range Environ() {
		if v, ok := strings.CutPrefix(kv, "PATH="); ok {
			path = v
		}
	}
	for _, dir := range filepath.SplitList(path) {
		if dir == "" || !filepath.IsAbs(dir) {
			continue
		}
		p := filepath.Join(dir, name)
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() && fi.Mode().Perm()&0o111 != 0 {
			return p, nil
		}
	}
	return "", &exec.Error{Name: name, Err: exec.ErrNotFound}
}

var errNoMarker = errors.New("the shell printed no environment")

// Capture runs shell as an interactive login shell with no input, in a
// session of its own, and returns the environment it ends with. The whole
// process group is killed when the shell ends or after limit.
func Capture(shell string, limit time.Duration) ([]string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	marker := "tuios-env-capture-" + hex.EncodeToString(b)
	script := "printf '%s' " + marker + "; command env -0; printf '%s' " + marker
	out, err := run(shell, []string{"-l", "-i", "-c", script}, append(os.Environ(), CaptureEnv+"=1"), limit)
	if err != nil && len(out) == 0 {
		return nil, err
	}
	return parse(out, marker)
}

func parse(out []byte, marker string) ([]string, error) {
	start := bytes.Index(out, []byte(marker))
	end := bytes.LastIndex(out, []byte(marker))
	if start < 0 || end <= start {
		return nil, errNoMarker
	}
	var env []string
	for item := range bytes.SplitSeq(out[start+len(marker):end], []byte{0}) {
		k, _, ok := bytes.Cut(item, []byte("="))
		if !ok || len(k) == 0 || bytes.ContainsAny(k, " \n\t") {
			continue
		}
		env = append(env, string(item))
	}
	if len(env) == 0 {
		return nil, errNoMarker
	}
	return env, nil
}

type capped struct {
	buf bytes.Buffer
}

func (c *capped) Write(p []byte) (int, error) {
	if room := maxOutput - c.buf.Len(); room > 0 {
		c.buf.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}
