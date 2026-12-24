//go:build mygo0

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const (
	liveSession = "work"
	liveLimit   = 200 * time.Millisecond
	liveWait    = 12 * time.Second
	liveDelay   = 10 * time.Millisecond
	liveBusy    = 3 * liveDelay
)

const standIn = `#!/bin/sh
if [ "$1" = auth ]; then echo '{"loggedIn": true}'; exit 0; fi
echo "stand-in agent in $(pwd)"
exec cat
`

type live struct {
	t       *testing.T
	base    string
	bin     string
	env     []string
	b       *backend
	app     *phone.App
	tt      *ui.Tester
	machine string
	near    *dc.Remote
	silent  atomic.Bool
}

func startLive(t *testing.T, w, h int) *live {
	t.Helper()
	bin := os.Getenv("TUIOS_BIN")
	if bin == "" {
		t.Skip("TUIOS_BIN is not set")
	}
	base, err := os.MkdirTemp("", "tl")
	if err != nil {
		t.Fatal(err)
	}
	l := &live{t: t, base: base, bin: bin}
	for _, kv := range os.Environ() {
		if k, _, _ := strings.Cut(kv, "="); !strings.HasPrefix(k, "TUIOS") && !strings.HasPrefix(k, "XDG_") && k != "HOME" && k != "SHELL" && k != "SSH_AUTH_SOCK" && k != "ENV" {
			l.env = append(l.env, kv)
		}
	}
	for _, k := range []string{"XDG_RUNTIME_DIR", "XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME", "HOME"} {
		dir := filepath.Join(base, strings.ToLower(k))
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		l.env = append(l.env, k+"="+dir)
	}
	l.env = append(l.env, "SHELL=/bin/sh", "PS1=$ ")
	agents := filepath.Join(base, "agents")
	if err := os.MkdirAll(agents, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agents, "claude"), []byte(standIn), 0o700); err != nil {
		t.Fatal(err)
	}
	l.env = append(l.env, "PATH="+agents+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Cleanup(func() {
		l.cli("kill-server")
		_ = os.RemoveAll(base)
	})
	l.must("new", liveSession, "--detach")

	b, err := newBackend(t.TempDir(), func() {
		if l.app != nil {
			l.app.Redraw()
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	l.b = b
	ssh := filepath.Join(base, "home", ".ssh")
	if err := os.MkdirAll(ssh, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ssh, "authorized_keys"), []byte(b.pub+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	server := exec.Command(bin, "server", "--listen", "127.0.0.1:0")
	server.Env = l.env
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = server.Process.Kill()
		_ = server.Wait()
	})
	var info struct {
		Pin  string `json:"pin"`
		Port int    `json:"port"`
	}
	l.until("the TRP server starts", func() bool {
		data, err := os.ReadFile(filepath.Join(base, "xdg_state_home", "tuios", "trp", "server.json"))
		return err == nil && json.Unmarshal(data, &info) == nil && info.Port != 0
	})
	addr := slowLink(t, &l.silent, fmt.Sprintf("127.0.0.1:%d", info.Port))
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if l.machine, err = b.Add(ctx, "tuios://"+addr+"?pin="+info.Pin, ""); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, c := range b.conns {
			c.stop()
		}
	})
	l.app = phone.New(b, phone.Hooks{}, phone.Settings{})
	l.app.SystemDark = true
	l.app.SetTab(phone.TabSessions)
	l.tt = ui.NewTesterWith(l.app.View, w, h, ui.TesterOptions{Dark: true})
	l.until("the machine connects", func() bool {
		ms := b.Snapshot().Machines
		return len(ms) == 1 && ms[0].Up() && ms[0].State.Fresh()
	})
	return l
}

func slowLink(t *testing.T, silent *atomic.Bool, to string) string {
	t.Helper()
	front, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = front.Close() })
	server, err := net.ResolveUDPAddr("udp", to)
	if err != nil {
		t.Fatal(err)
	}
	type packet struct {
		at   time.Time
		data []byte
	}
	relay := func(read func([]byte) (int, error), send func([]byte)) {
		line := make(chan packet, 4096)
		go func() {
			for p := range line {
				time.Sleep(time.Until(p.at))
				send(p.data)
			}
		}()
		defer close(line)
		buf := make([]byte, 64<<10)
		for {
			n, err := read(buf)
			if err != nil {
				return
			}
			if silent.Load() {
				continue
			}
			line <- packet{time.Now().Add(liveDelay), append([]byte(nil), buf[:n]...)}
		}
	}
	var client atomic.Pointer[net.UDPAddr]
	back, err := net.DialUDP("udp", nil, server)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = back.Close() })
	go relay(func(b []byte) (int, error) {
		n, from, err := front.ReadFrom(b)
		if a, ok := from.(*net.UDPAddr); ok {
			client.Store(a)
		}
		return n, err
	}, func(b []byte) { _, _ = back.Write(b) })
	go relay(back.Read, func(b []byte) {
		if a := client.Load(); a != nil {
			_, _ = front.WriteTo(b, a)
		}
	})
	return front.LocalAddr().String()
}

func (l *live) cli(args ...string) (string, error) {
	cmd := exec.Command(l.bin, args...)
	cmd.Env = l.env
	cmd.Dir = l.base
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (l *live) must(args ...string) string {
	l.t.Helper()
	out, err := l.cli(args...)
	if err != nil {
		l.t.Fatalf("tuios %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

func (l *live) trip() time.Duration {
	l.t.Helper()
	var worst time.Duration
	for range 3 {
		start := time.Now()
		if _, err := l.b.Windows(l.machine, liveSession); err != nil {
			return 0
		}
		worst = max(worst, time.Since(start))
	}
	return worst
}

func (l *live) draw() {
	if l.tt != nil && l.tt.FramePending() {
		l.tt.Frame()
	}
}

func (l *live) seen(ok func() bool) (time.Duration, bool) {
	start := time.Now()
	for time.Since(start) < liveWait {
		l.draw()
		if ok() {
			return time.Since(start), true
		}
		time.Sleep(2 * time.Millisecond)
	}
	return liveWait, false
}

func (l *live) until(what string, ok func() bool) {
	l.t.Helper()
	if _, done := l.seen(ok); !done {
		var texts []string
		if l.tt != nil {
			texts = l.tt.Texts()
			l.shot("failed")
		}
		l.t.Fatalf("never: %s. The screen: %q", what, texts)
	}
}

func (l *live) shot(name string) {
	dir := os.Getenv("LIVE_FRAMES")
	if dir == "" {
		return
	}
	l.tt.Advance(time.Second)
	l.tt.SetScale(2)
	l.tt.Frame()
	f, err := os.Create(filepath.Join(dir, strings.ReplaceAll(l.t.Name(), "/", "-")+"-"+name+".png"))
	if err != nil {
		l.t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, l.tt.Image()); err != nil {
		l.t.Fatal(err)
	}
	l.tt.SetScale(1)
	l.tt.Frame()
}

func (l *live) do(what, verb string, params map[string]any, ok func(out map[string]any) bool) {
	l.t.Helper()
	if _, set := params["session"]; !set && verb != "new-session" {
		params["session"] = liveSession
	}
	type reply struct {
		out map[string]any
		err error
	}
	before := l.trip()
	got := make(chan reply, 1)
	go func() {
		out, err := l.b.Do(l.machine, verb, params)
		got <- reply{out, err}
	}()
	var out map[string]any
	d, done := l.seen(func() bool {
		select {
		case r := <-got:
			if r.err != nil {
				l.t.Fatalf("%s: %v", verb, r.err)
			}
			if out = r.out; out == nil {
				out = map[string]any{}
			}
		default:
		}
		return out != nil && ok(out)
	})
	switch {
	case !done:
		l.shot(strings.ReplaceAll(what, " ", "-"))
		l.t.Errorf("%-28s not shown after %v. The screen: %q", what, liveWait, l.tt.Texts())
	case d > liveLimit:
		trip, limit := max(before, l.trip()), liveLimit
		if trip > liveBusy {
			limit = liveLimit * trip / (2 * liveDelay)
		}
		if crowded() {
			limit = max(limit, liveLimit*3/2)
		}
		say := l.t.Errorf
		if d <= limit {
			say = l.t.Logf
		}
		say("%-28s %4d ms, the limit is %d ms with a round trip of %d ms", what, d.Milliseconds(), limit.Milliseconds(), trip.Milliseconds())
	default:
		l.t.Logf("%-28s %4d ms", what, d.Milliseconds())
	}
}

func crowded() bool {
	data, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return false
	}
	first, _, _ := strings.Cut(string(data), " ")
	load, err := strconv.ParseFloat(first, 64)
	return err == nil && load > float64(runtime.NumCPU())
}

func (l *live) has(s string) func(map[string]any) bool {
	return func(map[string]any) bool { return l.tt.HasText(s) }
}

func (l *live) lacks(s string) func(map[string]any) bool {
	return func(map[string]any) bool { return !slices.Contains(l.tt.Texts(), s) }
}

func (l *live) rest() {
	for end := time.Now().Add(700 * time.Millisecond); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		l.draw()
	}
}

func (l *live) newPane(name string, workspace int) string {
	l.t.Helper()
	out, err := l.b.Do(l.machine, "new-window", map[string]any{"session": liveSession, "name": name, "focus": false})
	if err != nil {
		l.t.Fatal(err)
	}
	id, _ := out["window_id"].(string)
	if workspace > 0 {
		if _, err := l.b.Do(l.machine, "move-window", map[string]any{"session": liveSession, "window": id, "workspace": workspace}); err != nil {
			l.t.Fatal(err)
		}
	}
	return id
}

// TestLiveTiles changes a session from outside while the tablet shows its
// tiles. Each change is on the screen within 200 ms.
func TestLiveTiles(t *testing.T) {
	l := startLive(t, 1280, 800)
	l.tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	l.newPane("alpha", 0)
	l.newPane("beta", 0)
	l.until("the session is listed", func() bool { return l.tt.HasText(liveSession) })
	if err := l.tt.Click(liveSession); err != nil {
		t.Fatal(err)
	}
	l.until("the tiles show", func() bool { return l.tt.HasText("alpha") && l.tt.HasText("beta") })
	l.shot("tiles")
	l.rest()
	l.do("new pane", "new-window", map[string]any{"name": "gamma", "focus": false}, l.has("gamma"))
	l.rest()
	l.do("rename a pane", "set-window", map[string]any{"window": "gamma", "name": "delta"}, l.has("delta"))
	l.rest()
	l.do("split a pane", "split-window", map[string]any{"window": "alpha", "side": "right", "name": "half", "focus": false}, l.has("half"))
	l.rest()
	l.do("move a pane away", "move-window", map[string]any{"window": "delta", "workspace": 3}, func(map[string]any) bool { return !l.tt.HasText("delta") && l.tt.HasText("Workspace 3") })
	l.rest()
	l.do("name a workspace", "set-workspace-name", map[string]any{"workspace": 3, "name": "review"}, l.has("review"))
	l.rest()
	l.do("close a workspace", "close-window", map[string]any{"window": "delta"}, l.lacks("review"))
	l.rest()
	l.do("zoom a pane", "zoom-window", map[string]any{"window": "beta", "zoom": true}, l.has("Show workspace"))
	l.rest()
	l.do("zoom back", "zoom-window", map[string]any{"window": "beta", "zoom": false}, l.lacks("Show workspace"))
	l.rest()
	l.do("close a pane", "close-window", map[string]any{"window": "beta"}, l.lacks("beta"))
	l.rest()
	l.do("new session", "new-session", map[string]any{"name": "other"}, l.has("other"))
	l.rest()
	l.do("close a session", "kill-session", map[string]any{"session": "other"}, l.lacks("other"))
}

// TestLivePane closes, ends and renames what the open pane shows. The app says
// what happened and goes to the pane next to it, never to a pane that hangs.
func TestLivePane(t *testing.T) {
	l := startLive(t, 393, 852)
	l.newPane("alpha", 0)
	l.newPane("beta", 0)
	l.newPane("gamma", 0)
	l.newPane("far", 4)
	l.until("the session is listed", func() bool { return l.tt.HasText(liveSession) })
	click := func(s string) {
		t.Helper()
		l.until(s+" is on the screen", func() bool { return l.tt.HasText(s) })
		if err := l.tt.Click(s); err != nil {
			t.Fatal(err)
		}
	}
	open := func(name string) func(map[string]any) bool {
		return func(map[string]any) bool {
			texts := l.tt.Texts()
			i := slices.Index(texts, "Back")
			return i >= 0 && i+1 < len(texts) && texts[i+1] == name
		}
	}
	click(liveSession)
	l.rest()
	l.do("new pane in the list", "new-window", map[string]any{"name": "late", "focus": false}, l.has("late"))
	l.rest()
	l.do("close a pane in the list", "close-window", map[string]any{"window": "late"}, l.lacks("late"))
	click("alpha")
	l.until("alpha opens", func() bool { return open("alpha")(nil) })
	click("beta")
	l.until("beta opens", func() bool { return open("beta")(nil) })
	l.rest()
	l.do("close the open pane", "close-window", map[string]any{"window": "beta"}, func(map[string]any) bool {
		return open("alpha")(nil) && l.tt.HasText("The pane beta closed.")
	})
	l.shot("neighbor")
	l.rest()
	l.do("agent asks", "set-agent-state", map[string]any{"window": "alpha", "state": "needs_input", "message": "Which port?", "harness": "claude", "kind": "question"}, l.has("· claude"))
	l.rest()
	l.do("agent leaves", "set-agent-state", map[string]any{"window": "alpha", "state": "none"}, func(map[string]any) bool { return !l.tt.HasText("· claude") })
	l.rest()
	l.do("new pane in the strip", "new-window", map[string]any{"name": "fresh", "focus": false}, l.has("fresh"))
	l.rest()
	l.do("program ends", "send-text", map[string]any{"window": "alpha", "text": "exit\r"}, func(map[string]any) bool { return l.tt.HasText("The pane alpha closed.") })
	l.rest()
	l.do("rename the session", "rename-session", map[string]any{"name": "play"}, func(map[string]any) bool {
		for _, s := range l.tt.Texts() {
			if strings.Contains(s, "play · ") {
				return true
			}
		}
		return false
	})
	l.rest()
	l.do("end the session", "kill-session", map[string]any{"session": "play"}, l.has("The session play ended."))
	l.shot("ended")
}

func shown(dir string) string {
	if parts := strings.Split(dir, "/"); len(parts) > 3 {
		return ".../" + strings.Join(parts[len(parts)-2:], "/")
	}
	return dir
}

// TestLiveNoPanes closes every pane of a session and opens a new one from the
// screen that shows then, on a phone and on a tablet.
func TestLiveNoPanes(t *testing.T) {
	for name, size := range map[string][2]int{"phone": {393, 852}, "tablet": {1280, 800}} {
		t.Run(name, func(t *testing.T) {
			l := startLive(t, size[0], size[1])
			click := func(s string) {
				t.Helper()
				l.until(s+" is on the screen", func() bool { return l.tt.HasText(s) })
				if err := l.tt.Click(s); err != nil {
					t.Fatal(err)
				}
			}
			click(liveSession)
			ws, err := l.b.Windows(l.machine, liveSession)
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range ws {
				if _, err := l.b.Do(l.machine, "close-window", map[string]any{"session": liveSession, "window": w.ID}); err != nil {
					t.Fatal(err)
				}
			}
			l.until("the session without panes shows", func() bool { return l.tt.HasText("New pane") })
			l.rest()
			l.shot("empty")
			if where := l.machine + " · " + shown(l.base); !l.tt.HasText(where) {
				t.Errorf("the screen does not say %q: %q", where, l.tt.Texts())
			}
			click("New pane")
			l.until("the new pane shows", func() bool { return !l.tt.HasText("New pane") })
			ws, err = l.b.Windows(l.machine, liveSession)
			if err != nil || len(ws) != 1 || ws[0].Cwd != l.base {
				t.Fatalf("the session has the panes %v, want one in %s: %v", ws, l.base, err)
			}
			l.rest()
			l.shot("opened")
		})
	}
}

// TestLiveStartAgent starts an agent from the screen of a session without
// panes, first in the folder of the session and then in one chosen there. The
// agent is a stand-in program that prints its folder.
func TestLiveStartAgent(t *testing.T) {
	for name, size := range map[string][2]int{"phone": {393, 852}, "tablet": {1280, 800}} {
		t.Run(name, func(t *testing.T) {
			l := startLive(t, size[0], size[1])
			project := filepath.Join(l.base, "project")
			if err := os.Mkdir(project, 0o700); err != nil {
				t.Fatal(err)
			}
			run := func(verb string, params map[string]any) {
				t.Helper()
				if _, err := l.b.Do(l.machine, verb, params); err != nil {
					t.Fatalf("%s: %v", verb, err)
				}
			}
			click := func(s string) {
				t.Helper()
				l.until(s+" is on the screen", func() bool { _, ok := l.tt.Access(s); return ok })
				if err := l.tt.Click(s); err != nil {
					t.Fatal(err)
				}
			}
			clear := func() {
				t.Helper()
				ws, err := l.b.Windows(l.machine, liveSession)
				if err != nil {
					t.Fatal(err)
				}
				for _, w := range ws {
					run("close-window", map[string]any{"session": liveSession, "window": w.ID})
				}
				l.until("the session without panes shows", func() bool { _, ok := l.tt.Access("Start Claude Code"); return ok })
				l.rest()
			}
			started := func(dir, shot string) {
				t.Helper()
				var ws []dc.WindowRow
				l.until("the agent runs in "+dir, func() bool {
					ws, _ = l.b.Windows(l.machine, liveSession)
					return len(ws) == 1 && ws[0].Cwd == dir
				})
				out, err := l.b.Do(l.machine, "capture-pane", map[string]any{"session": liveSession, "window": ws[0].ID, "unwrap": true})
				if text, _ := out["content"].(string); err != nil || !strings.Contains(text, "stand-in agent in "+dir) {
					t.Fatalf("the pane shows %q: %v", text, err)
				}
				l.until("the app leaves the screen", func() bool { _, ok := l.tt.Access("Start Claude Code"); return !ok })
				l.rest()
				l.shot(shot)
			}
			run("start-agent", map[string]any{"session": "other", "agent": "claude", "cwd": project, "no_wait": true})
			click(liveSession)
			clear()
			click("Start Claude Code")
			started(l.base, "own-folder")
			clear()
			click("Open in " + project)
			l.rest()
			l.shot("chosen")
			click("Start Claude Code")
			started(project, "chosen-folder")
		})
	}
}
