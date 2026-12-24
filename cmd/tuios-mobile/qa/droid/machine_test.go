package droid

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const pairID = "walktest1"

// machine is a tuios daemon with folders of its own, and an SSH server that
// lets the app in.
type machine struct {
	t   testing.TB
	bin string
	dir string
	env []string
}

func startMachine(t testing.TB) *machine {
	t.Helper()
	m := &machine{t: t, dir: t.TempDir(), bin: os.Getenv("TUIOS_BIN")}
	if m.bin == "" {
		m.bin = m.build("../../../..", "./cmd/tuios")
	}
	run, err := os.MkdirTemp("/tmp", "walkrun")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(run) })
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); !strings.HasPrefix(name, "TUIOS") && !strings.HasPrefix(name, "XDG_") && name != "HOME" && name != "SHELL" && name != "SSH_AUTH_SOCK" {
			m.env = append(m.env, kv)
		}
	}
	m.env = append(m.env, "SHELL=/bin/sh", "XDG_RUNTIME_DIR="+run, "HOME="+m.dir)
	for _, name := range []string{"config", "state", "cache", "data"} {
		m.env = append(m.env, "XDG_"+strings.ToUpper(name)+"_HOME="+filepath.Join(m.dir, name))
	}
	if err := os.MkdirAll(filepath.Join(m.dir, "config", "tuios"), 0o700); err != nil {
		t.Fatal(err)
	}
	config := "[hosts.phone]\npair = \"" + pairID + "\"\nallow = [\"list\", \"mail\", \"open\", \"write\", \"respond\"]\n"
	if err := os.WriteFile(filepath.Join(m.dir, "config", "tuios", "config.toml"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.command("kill-server").Run() })
	m.run("new", "-d", "web")
	return m
}

func (m *machine) build(module, pkg string) string {
	m.t.Helper()
	out := filepath.Join(m.dir, filepath.Base(pkg))
	cmd := exec.Command("go", "build", "-o", out, pkg)
	cmd.Dir = module
	cmd.Env = append(os.Environ(), "GOWORK=off")
	if msg, err := cmd.CombinedOutput(); err != nil {
		m.t.Fatalf("build %s: %v\n%s", pkg, err, msg)
	}
	return out
}

func (m *machine) command(args ...string) *exec.Cmd {
	cmd := exec.Command(m.bin, args...)
	cmd.Env, cmd.Dir = m.env, m.dir
	return cmd
}

func (m *machine) run(args ...string) string {
	m.t.Helper()
	out, err := m.command(args...).CombinedOutput()
	if err != nil {
		m.t.Fatalf("tuios %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// trust lets the device with the public key in.
func (m *machine) trust(key string) {
	m.t.Helper()
	if err := os.WriteFile(filepath.Join(m.dir, "authorized_keys"), []byte(key+"\n"), 0o600); err != nil {
		m.t.Fatal(err)
	}
}

// listen starts the SSH server and returns its port.
func (m *machine) listen() string {
	m.t.Helper()
	bin := os.Getenv("TUIOS_DEVHOST")
	if bin == "" {
		bin = m.build("../..", "./devhost")
	}
	host := exec.Command(bin, "-dir", m.dir, "-listen", "127.0.0.1:0", "-tuios", m.bin, "-device", "phone", "-pair", pairID)
	host.Env = m.env
	out, err := host.StderrPipe()
	if err != nil {
		m.t.Fatal(err)
	}
	if err := host.Start(); err != nil {
		m.t.Fatal(err)
	}
	m.t.Cleanup(func() {
		_ = host.Process.Kill()
		_ = host.Wait()
	})
	lines := bufio.NewScanner(out)
	for lines.Scan() {
		if found := regexp.MustCompile(`listening on \S+:(\d+),`).FindStringSubmatch(lines.Text()); found != nil {
			go func() {
				for lines.Scan() {
				}
			}()
			return found[1]
		}
	}
	m.t.Fatal("the SSH server does not start")
	return ""
}
