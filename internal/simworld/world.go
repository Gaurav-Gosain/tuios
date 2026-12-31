//go:build sim

package simworld

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/adrg/xdg"
	"github.com/charmbracelet/x/xpty"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/daemonsock"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/ptyspawn"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

// World holds the programs that panes can run.
type World struct {
	T        *testing.T
	bin      string
	screens  bool
	mu       sync.Mutex
	programs map[string]Program
}

// Run runs test in a world of its own with a virtual clock. Bubble Tea leaves
// the commands that still wait on a channel behind when a program ends, so the
// goroutines that a client leaves are no fault.
func Run(t *testing.T, test func(w *World)) {
	t.Helper()
	log.SetOutput(io.Discard)
	session.WorldKernelOff()
	t.Cleanup(xdg.Reload)
	t.Setenv("SHELL", "/bin/sh")
	state := t.TempDir()
	bin := filepath.Join(state, "bin")
	if err := os.Mkdir(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("XDG_CONFIG_HOME", state)
	t.Setenv("XDG_RUNTIME_DIR", state)
	xdg.Reload()
	defer session.WorldStateDir(state)()
	was := ptyspawn.NewGuestPty
	defer func() { ptyspawn.NewGuestPty, daemonsock.Memory = was, nil }()
	var w *World
	defer func() {
		if r := recover(); r != nil && (w == nil || !w.screens || !strings.Contains(fmt.Sprint(r), "blocked goroutines remain")) {
			panic(r)
		}
	}()
	synctest.Test(t, func(t *testing.T) {
		w = &World{T: t, bin: bin, programs: map[string]Program{}}
		ptyspawn.NewGuestPty = func(width, height int) (xpty.Pty, error) {
			return newProc(width, height, w.program), nil
		}
		test(w)
	})
}

// Install puts a program in the world's PATH.
func (w *World) Install(name string, p Program) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.programs[name] = p
	if err := os.WriteFile(filepath.Join(w.bin, name), nil, 0o700); err != nil { //nolint:gosec // The daemon looks for a program that it may run.
		w.T.Fatal(err)
	}
}

func (w *World) program(name string) Program {
	w.mu.Lock()
	defer w.mu.Unlock()
	if p, ok := w.programs[name]; ok {
		return p
	}
	return idle
}

func idle(p *Proc) int {
	b := make([]byte, 4096)
	line := ""
	p.Print("$ ")
	for {
		n, err := p.Keys(b)
		if err != nil {
			return 0
		}
		for _, c := range string(b[:n]) {
			switch c {
			case '\r', '\n':
				p.Print("\r\n")
				if line == "exit" {
					return 0
				}
				if say, ok := strings.CutPrefix(line, "echo "); ok {
					p.Print(strings.ReplaceAll(say, "\"\"", "") + "\r\n")
				}
				line = ""
				p.Print("$ ")
			default:
				line += string(c)
				p.Print(string(c))
			}
		}
	}
}

// Machine is one daemon.
type Machine struct {
	w *World
	D *session.Daemon
	l *listener
}

// Machine starts a daemon with the settings of the config file. change edits
// them before the start.
func (w *World) Machine(change ...func(*session.DaemonConfig)) *Machine {
	w.T.Helper()
	uc, err := config.LoadUserConfig()
	if err != nil {
		w.T.Fatal(err)
	}
	off := false
	cfg := session.DaemonConfigFromUser(uc)
	for _, edit := range change {
		edit(cfg)
	}
	cfg.Version, cfg.DisableAutoRestore, cfg.SharedProcess = "test", true, true
	cfg.Checkpoints.Enabled = &off
	m := &Machine{w: w, D: session.NewDaemon(cfg), l: newListener()}
	m.D.StartInWorld(m.l)
	w.T.Cleanup(m.D.Stop)
	return m
}

// Settle returns when no goroutine of the world can go on without time.
func (w *World) Settle() { synctest.Wait() }

// Sleep lets d of virtual time pass, and then settles.
func (w *World) Sleep(d time.Duration) {
	time.Sleep(d)
	synctest.Wait()
}

// Until lets time pass in steps until ok, for at most limit.
func (w *World) Until(what string, limit time.Duration, ok func() (bool, string)) time.Duration {
	w.T.Helper()
	start := time.Now()
	for {
		synctest.Wait()
		done, state := ok()
		if done {
			return time.Since(start)
		}
		if time.Since(start) >= limit {
			w.T.Fatalf("%s: not in %s of virtual time. The last state:\n%s", what, limit, state)
		}
		w.Sleep(100 * time.Millisecond)
	}
}

func setMemory(dial func(string) (net.Conn, error)) { daemonsock.Memory = dial }

type params = map[string]any

// Dial connects to the daemon as the program in a pane, or as the person when
// pane is "".
func (m *Machine) Dial(pane string) (net.Conn, error) { return m.l.dial(pane) }

// Try calls a verb and returns its result or its error text.
func (m *Machine) Try(pane, verb string, p map[string]any) (map[string]any, error) {
	c, err := m.Dial(pane)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	line, err := jsonx.Marshal(params{"id": 1, "verb": verb, "params": p})
	if err != nil {
		return nil, err
	}
	if _, err := c.Write(append(line, '\n')); err != nil {
		return nil, err
	}
	b, err := bufio.NewReader(c).ReadBytes('\n')
	if err != nil {
		return nil, errfmt.Errorf("%s: read the reply: %w", verb, err)
	}
	var r struct {
		Result map[string]any
		Error  *struct{ Code, Message string }
	}
	if err := jsonx.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	if r.Error != nil {
		return nil, errors.New(verb + ": " + r.Error.Code + ": " + r.Error.Message)
	}
	return r.Result, nil
}

// Call calls a verb that must not fail.
func (m *Machine) Call(pane, verb string, p map[string]any) map[string]any {
	m.w.T.Helper()
	r, err := m.Try(pane, verb, p)
	if err != nil {
		m.w.T.Fatalf("%v", err)
	}
	return r
}

// Text is any part of a result as JSON.
func Text(v any) string {
	b, _ := json.MarshalIndent(v, "", " ")
	return string(b)
}

// Rows is a list of objects in a result.
func Rows(r map[string]any, key string) []map[string]any {
	list, _ := r[key].([]any)
	out := make([]map[string]any, 0, len(list))
	for _, x := range list {
		if o, ok := x.(map[string]any); ok {
			out = append(out, o)
		}
	}
	return out
}

// Str is a field of a result, "" when it is absent. A dot goes one level down.
func Str(r map[string]any, key string) string {
	head, rest, deep := strings.Cut(key, ".")
	if deep {
		in, _ := r[head].(map[string]any)
		return Str(in, rest)
	}
	s, _ := r[head].(string)
	return s
}

type peer struct {
	net.Conn
	pane string
}

func (p peer) Pane() string { return p.pane }

type listener struct {
	conns  chan net.Conn
	done   chan struct{}
	closed sync.Once
}

func newListener() *listener {
	return &listener{conns: make(chan net.Conn), done: make(chan struct{})}
}

func (l *listener) dial(pane string) (net.Conn, error) {
	near, far := net.Pipe()
	select {
	case l.conns <- peer{far, pane}:
		return near, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *listener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *listener) Close() error {
	l.closed.Do(func() { close(l.done) })
	return nil
}

func (l *listener) Addr() net.Addr { return addr{} }

type addr struct{}

func (addr) Network() string { return "memory" }
func (addr) String() string  { return "memory" }
