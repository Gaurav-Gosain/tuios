//go:build mygo0

package main

import (
	"bufio"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/internal/dial"
)

type touchRig struct {
	t     *testing.T
	tuios string
	env   []string
	dir   string
	b     *backend
}

const rigPair = "pairtest1"

func newTouchRig(t *testing.T, allow ...string) *touchRig {
	t.Helper()
	if os.Getenv("TUIOS_E2E") != "1" {
		t.Skip("set TUIOS_E2E=1 to run the app against a real daemon")
	}
	dir, err := os.MkdirTemp("", "tt")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	r := &touchRig{t: t, dir: dir, tuios: os.Getenv("TUIOS_BIN")}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if r.tuios == "" {
		r.tuios = filepath.Join(dir, "tuios")
		build(t, root, r.tuios, "./cmd/tuios")
	}
	devhost := filepath.Join(dir, "devhost")
	build(t, filepath.Join(root, "cmd/tuios-mobile"), devhost, "./devhost")

	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "TUIOS_") && !strings.HasPrefix(kv, "XDG_") && !strings.HasPrefix(kv, "SSH_") {
			r.env = append(r.env, kv)
		}
	}
	for _, name := range []string{"RUNTIME_DIR", "CONFIG_HOME", "STATE_HOME", "CACHE_HOME", "DATA_HOME"} {
		d := filepath.Join(dir, strings.ToLower(name[:3]))
		if err := os.MkdirAll(filepath.Join(d, "tuios"), 0o700); err != nil {
			t.Fatal(err)
		}
		r.env = append(r.env, "XDG_"+name+"="+d)
	}
	if len(allow) == 0 {
		allow = []string{"list", "mail", "open", "write", "respond"}
	}
	r.allow(allow...)
	r.run("new", "-d", "qa")
	t.Cleanup(func() { _ = r.command("kill-server").Run() })

	_, pub, err := dial.LoadKey(dir, "tuios-mobile")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "authorized_keys"), []byte(pub), 0o600); err != nil {
		t.Fatal(err)
	}
	host := exec.Command(devhost, "-dir", dir, "-listen", "127.0.0.1:0", "-tuios", r.tuios, "-device", "phone", "-pair", rigPair)
	host.Env = r.env
	out, err := host.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := host.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = host.Process.Kill()
		_ = host.Wait()
	})
	lines := bufio.NewScanner(out)
	var addr string
	for addr == "" && lines.Scan() {
		if m := regexp.MustCompile(`listening on (\S+),`).FindStringSubmatch(lines.Text()); m != nil {
			addr = m[1]
		}
	}
	go func() {
		for lines.Scan() {
		}
	}()
	machines, _ := json.Marshal([]saved{{Name: "devbox", Addr: addr, User: "qa", Command: "tuios", Device: "phone"}})
	if err := os.WriteFile(filepath.Join(dir, "machines.json"), machines, 0o600); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *touchRig) allow(rights ...string) {
	r.t.Helper()
	config := "[hosts.phone]\npair = \"" + rigPair + "\"\nallow = [\"" + strings.Join(rights, "\", \"") + "\"]\n"
	if err := os.WriteFile(filepath.Join(r.dir, "con", "tuios", "config.toml"), []byte(config), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func build(t *testing.T, dir, out, pkg string) {
	t.Helper()
	cmd := exec.Command("go", "build", "-o", out, pkg)
	cmd.Dir = dir
	if strings.HasSuffix(dir, "tuios-mobile") {
		cmd.Env = append(os.Environ(), "GOWORK=off")
	}
	if msg, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build %s: %v\n%s", pkg, err, msg)
	}
}

func (r *touchRig) command(args ...string) *exec.Cmd {
	cmd := exec.Command(r.tuios, args...)
	cmd.Env, cmd.Dir = r.env, r.dir
	return cmd
}

func (r *touchRig) run(args ...string) string {
	r.t.Helper()
	out, err := r.command(args...).CombinedOutput()
	if err != nil {
		r.t.Fatalf("tuios %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

func (r *touchRig) pane(name, want string, argv ...string) string {
	r.t.Helper()
	id := strings.TrimSpace(r.run(append([]string{"new-window", "-s", "qa", "--no-focus", "--print-id", name, "--"}, argv...)...))
	var got string
	if !waitFor(20*time.Second, func() bool {
		got = r.run("capture-pane", "-s", "qa", "-w", id)
		return strings.Contains(got, want)
	}) {
		r.t.Fatalf("%s does not show %q:\n%s", name, want, got)
	}
	return id
}

func waitFor(d time.Duration, ok func() bool) bool {
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return true
		}
	}
	return ok()
}

type tablet struct {
	t    *testing.T
	tt   *ui.Tester
	b    *backend
	pane phone.Pane
}

func (r *touchRig) open(window, want string) *tablet {
	r.t.Helper()
	b, err := newBackend(r.dir, func() {})
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() {
		for _, c := range b.conns {
			c.stop()
		}
	})
	app := phone.New(b, phone.Hooks{}, phone.Settings{})
	if !waitFor(20*time.Second, func() bool { m := b.Snapshot().Machines; return len(m) == 1 && m[0].Up() }) {
		r.t.Fatalf("the app does not connect: %+v", b.Snapshot().Machines)
	}
	app.Open(phone.Route{Machine: "devbox", Session: "qa", Window: window, Title: "pane"}, false)
	tab := &tablet{t: r.t, b: b, tt: ui.NewTesterWith(app.View, 1280, 800, ui.TesterOptions{Dark: true})}
	tab.tt.Frame()
	b.mu.Lock()
	for p := range b.panes {
		tab.pane = p
	}
	b.mu.Unlock()
	if tab.pane == nil {
		r.t.Fatal("no pane opened")
	}
	if !tab.until(func() bool { return strings.Contains(tab.text(), want) }) {
		r.t.Fatalf("the app does not show %q:\n%s", want, tab.text())
	}
	return tab
}

func (tab *tablet) until(ok func() bool) bool {
	return waitFor(10*time.Second, func() bool {
		tab.tt.Frame()
		return ok()
	})
}

func (tab *tablet) text() string {
	var b strings.Builder
	for _, l := range tab.pane.Term().Frame().Lines {
		for _, run := range l.Runs {
			b.WriteString(run.Text)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func (tab *tablet) drag(dy float32) {
	const steps = 30
	x, y := float32(500), float32(400)-dy/2
	step := func() {
		tab.tt.Advance(16 * time.Millisecond)
		time.Sleep(16 * time.Millisecond)
	}
	tab.tt.FingerDown(x, y)
	for i := 1; i <= steps; i++ {
		step()
		tab.tt.FingerMove(x, y+dy*float32(i)/steps)
		tab.tt.Frame()
	}
	for range steps {
		step()
		tab.tt.Frame()
	}
	tab.tt.FingerUp(x, y+dy)
	tab.tt.Frame()
}

const rowOnTablet = 18 * 1.45

var lineNumber = regexp.MustCompile(`line (\d{4})`)

func (tab *tablet) top() int {
	if m := lineNumber.FindStringSubmatch(tab.text()); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	return -1
}

// TestFingerScrollsPrograms: a finger that drags over a pane scrolls the
// program in it by as many rows as it goes, up and back down, when the app
// opened the pane after the program started. The app draws a pane of 80
// columns on a tablet with rows of rowOnTablet DIPs.
func TestFingerScrollsPrograms(t *testing.T) {
	r := newTouchRig(t)
	var text strings.Builder
	for i := range 2000 {
		text.WriteString("line " + strconv.Itoa(10000 + i)[1:] + "\n")
	}
	doc := filepath.Join(r.dir, "doc")
	if err := os.WriteFile(doc, []byte(text.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	r.run("new", "-d", "inner")
	log := strings.TrimSpace(r.run("new-window", "-s", "inner", "--print-id", "log", "--", "sh", "-c", "cat "+doc+"; exec sleep 600"))
	r.run("zoom-window", "-s", "inner", "-w", log, "--on")
	for _, c := range []struct {
		name, want string
		argv       []string
	}{
		{"less", "line 0500", []string{"less", "+500", doc}},
		{"lessmouse", "line 0500", []string{"less", "--mouse", "+500", doc}},
		{"vimmouse", "line 0500", []string{"vim", "-u", "NONE", "-N", "+set mouse=a scrolloff=0", "+500", doc}},
		{"history", "line 1999", []string{"sh", "-c", "cat " + doc + "; exec sleep 600"}},
		{"nested", "line 1999", []string{r.tuios, "attach", "inner"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if _, err := exec.LookPath(c.argv[0]); err != nil {
				t.Skip(err)
			}
			r.t = t
			tab := r.open(r.pane(c.name, c.want, c.argv...), c.want)
			mode := tab.pane.Term().WheelMode()
			start := tab.top()
			for _, way := range []int{1, -1} {
				from := tab.top()
				tab.drag(float32(way) * 10 * rowOnTablet)
				rows := 0
				if !tab.until(func() bool { rows = way * (from - tab.top()); return tab.top() >= 0 && rows >= 8 && rows <= 12 }) {
					t.Fatalf("a drag of 10 rows moved %d of the program's, from line %d, modes %+v\n%s", rows, start, mode, tab.text())
				}
				t.Logf("modes %+v: 10 rows of the finger moved %d", mode, rows)
			}
		})
	}
}
