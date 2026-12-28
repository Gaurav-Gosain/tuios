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

func (r *touchRig) forced() string {
	return "command=\"tuios stdio-proxy --as phone --pair " + rigPair + "\",restrict "
}

func (r *touchRig) serveTRP(env ...string) (stop func()) {
	r.t.Helper()
	_, pub, err := dial.LoadKey(r.dir, "tuios-mobile")
	if err != nil {
		r.t.Fatal(err)
	}
	keys := filepath.Join(r.dir, "trp_keys")
	line := r.forced() + strings.TrimSpace(pub) + "\n"
	if err := os.WriteFile(keys, []byte(line), 0o600); err != nil {
		r.t.Fatal(err)
	}
	log, err := os.Create(filepath.Join(r.dir, "trp.log"))
	if err != nil {
		r.t.Fatal(err)
	}
	cmd := r.command("server", "--listen", "127.0.0.1:0", "--authorized-keys", keys)
	cmd.Env = append(append([]string{}, r.env...), env...)
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		r.t.Fatal(err)
	}
	stopped := false
	stop = func() {
		if !stopped {
			stopped = true
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			_ = log.Close()
		}
	}
	r.t.Cleanup(stop)
	if !waitFor(20*time.Second, func() bool {
		data, _ := os.ReadFile(filepath.Join(r.dir, "sta", "tuios", "trp", "server.json"))
		return strings.Contains(string(data), "SHA256:")
	}) {
		b, _ := os.ReadFile(log.Name())
		r.t.Fatalf("the TRP server does not run:\n%s", b)
	}
	return stop
}

func (r *touchRig) app() *backend {
	r.t.Helper()
	b, err := newBackend(r.dir, func() {})
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { stopAll(b) })
	return b
}

func stopAll(b *backend) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, c := range b.conns {
		c.stop()
	}
}

func (r *touchRig) up(b *backend, via string, within time.Duration) phone.Machine {
	r.t.Helper()
	var m phone.Machine
	if !waitFor(within, func() bool { m = b.Snapshot().Machines[0]; return m.Up() && m.Via == via }) {
		log, _ := os.ReadFile(filepath.Join(r.dir, "trp.log"))
		r.t.Fatalf("the app is not up over %s: status %+v, advice %q, via %q\n%s", via, m.Status, m.Advice, m.Via, log)
	}
	return m
}

func (r *touchRig) learn() {
	r.t.Helper()
	b := r.app()
	r.up(b, "SSH", 20*time.Second)
	if !waitFor(10*time.Second, func() bool {
		var list []saved
		data, _ := os.ReadFile(filepath.Join(r.dir, "machines.json"))
		return json.Unmarshal(data, &list) == nil && len(list) == 1 && list[0].TRPPin != ""
	}) {
		r.t.Fatal("the app did not learn the TRP server over SSH")
	}
	stopAll(b)
}
