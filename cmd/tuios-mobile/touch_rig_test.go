package main

import (
	"bufio"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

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
