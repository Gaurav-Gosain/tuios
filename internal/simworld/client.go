//go:build sim

package simworld

import (
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/x/ansi"
	"tuios.dev/vt"

	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/input"
	"github.com/Gaurav-Gosain/tuios/internal/localclient"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/termio"
)

// Config writes the config file that the clients of the world load.
func (w *World) Config(text string) {
	w.T.Helper()
	at := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "tuios", "config.toml")
	if err := os.MkdirAll(filepath.Dir(at), 0o700); err != nil {
		w.T.Fatal(err)
	}
	if err := os.WriteFile(at, []byte(text), 0o600); err != nil {
		w.T.Fatal(err)
	}
}

// Client is the whole tuios client, on a terminal in memory.
type Client struct {
	w    *World
	keys *io.PipeWriter
	mu   sync.Mutex
	em   *vt.Emulator
	cols int
	rows int
}

type screen struct{ c *Client }

func (s screen) Write(b []byte) (int, error) {
	s.c.mu.Lock()
	defer s.c.mu.Unlock()
	return s.c.em.Write(b)
}

// Attach starts a client on a session of the machine, and makes the session
// when it does not exist.
func (m *Machine) Attach(sess string, cols, rows int) *Client {
	t := m.w.T
	t.Helper()
	m.w.screens = true
	c := &Client{w: m.w, em: vt.NewEmulator(cols, rows), cols: cols, rows: rows}
	in, keys := io.Pipe()
	c.keys = keys
	env := []string{"TERM=xterm-256color", "COLORTERM=truecolor", "LANG=C.UTF-8"}
	getenv := func(k string) string {
		for _, kv := range env {
			if v, ok := strings.CutPrefix(kv, k+"="); ok {
				return v
			}
		}
		return ""
	}
	caps := &app.HostCapabilities{Term: "xterm-256color", CellWidth: 8, CellHeight: 16, Cols: cols, Rows: rows}
	app.SetClientCapabilities(caps)
	app.SetInputHandler(input.HandleInput)
	m.Home()
	userConfig, settings := localclient.LoadConfig(getenv, config.Overrides{})
	client := session.NewTUIClient()
	if err := client.ConnectWithCapabilities("test", cols, rows, app.ClientCapabilitiesOf(caps, settings.ImageSymbols)); err != nil {
		t.Fatal(err)
	}
	state, err := client.AttachSession(sess, true, cols, rows)
	if err != nil {
		t.Fatal(err)
	}
	client.StartReadLoop()
	lc := localclient.New(localclient.Pipe{In: in, Out: screen{c}, Env: env, Width: cols, Height: rows, Output: termio.Output{Raw: true}}, app.OSOptions{
		Client: app.ClientLocal, KeybindRegistry: config.NewKeybindRegistry(userConfig), UserConfig: userConfig,
		Settings: settings, Caps: caps, Width: cols, Height: rows,
		IsDaemonSession: true, DaemonClient: client, SessionName: client.SessionName(),
	}, state)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = lc.Run()
		lc.Close()
	}()
	t.Cleanup(func() {
		lc.Program.Quit()
		<-done
		_ = keys.Close()
		_ = in.Close()
		_ = client.Close()
	})
	return c
}

// Home makes the machine the one whose socket a client dials.
func (m *Machine) Home() {
	setMemory(func(string) (net.Conn, error) { return m.Dial("") })
}

// Keys types on the keyboard.
func (c *Client) Keys(s string) {
	c.w.T.Helper()
	if _, err := io.WriteString(c.keys, s); err != nil {
		c.w.T.Fatal(err)
	}
	c.w.Settle()
}

// Click clicks the left button on a cell.
func (c *Client) Click(x, y int) {
	c.w.T.Helper()
	c.Keys(fmt.Sprintf("\x1b[<0;%d;%dM", x+1, y+1))
	c.w.Sleep(20 * time.Millisecond)
	c.Keys(fmt.Sprintf("\x1b[<0;%d;%dm", x+1, y+1))
}

// Esc presses Esc, and leaves the time that tells it from a sequence.
func (c *Client) Esc() {
	c.w.T.Helper()
	c.Keys("\x1b")
	c.w.Sleep(200 * time.Millisecond)
}

// Screen is the text on the screen.
func (c *Client) Screen() string {
	c.w.Settle()
	c.mu.Lock()
	defer c.mu.Unlock()
	return ansi.Strip(c.em.Render())
}

// Line is one row of the screen.
func (c *Client) Line(row int) string {
	lines := strings.Split(c.Screen(), "\n")
	if row >= len(lines) {
		return ""
	}
	return lines[row]
}

// Shows waits for text on the screen.
func (c *Client) Shows(text string, limit time.Duration) time.Duration {
	c.w.T.Helper()
	return c.w.Until("the screen shows "+text, limit, func() (bool, string) {
		s := c.Screen()
		return strings.Contains(s, text), s
	})
}
