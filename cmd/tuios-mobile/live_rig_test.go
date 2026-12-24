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
	"sync"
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
	heard   atomic.Pointer[func()]
	copied  string
	traffic traffic
}

type traffic struct {
	mu             sync.Mutex
	packets, bytes int
	wakes          int
	last           time.Time
}

func (f *traffic) add(n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if time.Since(f.last) > time.Second {
		f.wakes++
	}
	f.packets, f.bytes, f.last = f.packets+1, f.bytes+n, time.Now()
}

func (f *traffic) take() (packets, bytes, wakes int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	packets, bytes, wakes = f.packets, f.bytes, f.wakes
	f.packets, f.bytes, f.wakes = 0, 0, 0
	return packets, bytes, wakes
}

func startLive(t *testing.T, w, h float32, allow ...string) *live {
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
	config := "[agents.approvals]\nenabled = [\"claude-code\"]\nhold_seconds = 60\n"
	if len(allow) > 0 {
		config += "[hosts.phone]\npair = \"" + rigPair + "\"\nallow = [\"" + strings.Join(allow, "\", \"") + "\"]\n"
	}
	dir := filepath.Join(base, "xdg_config_home", "tuios")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	l.must("new", liveSession, "--detach")

	b, err := newBackend(t.TempDir(), func() {
		if l.app != nil {
			l.app.Redraw()
		}
		if fn := l.heard.Load(); fn != nil {
			go (*fn)()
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
	line := b.pub
	if len(allow) > 0 {
		line = `command="tuios stdio-proxy --as phone --pair ` + rigPair + `",restrict ` + line
	}
	if err := os.WriteFile(filepath.Join(ssh, "authorized_keys"), []byte(line+"\n"), 0o600); err != nil {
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
	addr := slowLink(t, &l.silent, &l.traffic, fmt.Sprintf("127.0.0.1:%d", info.Port))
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
	l.app = phone.New(b, phone.Hooks{Copy: func(s string) { l.copied = s }}, phone.Settings{KeyBar: phone.KeyBarAlways})
	l.tt = ui.NewTesterWith(l.app.View, w, h, ui.TesterOptions{Dark: true})
	l.until("the machine connects", func() bool {
		ms := b.Snapshot().Machines
		return len(ms) == 1 && ms[0].Up() && ms[0].State.Fresh()
	})
	return l
}

func slowLink(t *testing.T, silent *atomic.Bool, count *traffic, to string) string {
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
			count.add(n)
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
	if l.tt != nil {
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
