package simapp

import (
	"bufio"
	"cmp"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

const pairID = "simtest1"

type machine struct {
	t   *testing.T
	bin string
	dir string
	env []string
}

func startMachine(t *testing.T) *machine {
	t.Helper()
	m := &machine{t: t, dir: t.TempDir(), bin: os.Getenv("TUIOS_BIN")}
	if m.bin == "" {
		m.bin = m.build("../../../..", "./cmd/tuios")
	}
	run, err := os.MkdirTemp("/tmp", "simrun")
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

func (m *machine) run(args ...string) {
	m.t.Helper()
	if out, err := m.command(args...).CombinedOutput(); err != nil {
		m.t.Fatalf("tuios %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

func (m *machine) listen(key string) string {
	m.t.Helper()
	if err := os.WriteFile(filepath.Join(m.dir, "authorized_keys"), []byte(key+"\n"), 0o600); err != nil {
		m.t.Fatal(err)
	}
	host := exec.Command(m.build("../..", "./devhost"), "-dir", m.dir, "-listen", "127.0.0.1:0", "-tuios", m.bin, "-device", "phone", "-pair", pairID)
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
		if found := regexp.MustCompile(`listening on (\S+),`).FindStringSubmatch(lines.Text()); found != nil {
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

func (m *machine) until(what string, ok func() bool) {
	m.t.Helper()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		if ok() {
			return
		}
	}
	m.t.Fatalf("after 30 seconds, not yet: %s", what)
}

func (m *machine) serve(key string) {
	m.t.Helper()
	keys, state := filepath.Join(m.dir, "server_keys"), filepath.Join(m.dir, "state", "tuios", "trp", "server.json")
	line := "command=\"tuios stdio-proxy --as phone --pair " + pairID + "\",restrict " + key + "\n"
	if err := os.WriteFile(keys, []byte(line), 0o600); err != nil {
		m.t.Fatal(err)
	}
	server := m.command("server", "--listen", "127.0.0.1:0", "--authorized-keys", keys)
	if err := server.Start(); err != nil {
		m.t.Fatal(err)
	}
	m.t.Cleanup(func() {
		_ = server.Process.Kill()
		_ = server.Wait()
	})
	m.until("the tuios:// server starts", func() bool {
		data, _ := os.ReadFile(state)
		return strings.Contains(string(data), "SHA256:")
	})
}

func (m *machine) converse(window, prompt, answer string) {
	m.t.Helper()
	path := filepath.Join(m.dir, ".claude", "projects", "web", "sim.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		m.t.Fatal(err)
	}
	at := time.Now().UTC().Format(time.RFC3339)
	var lines []byte
	for _, record := range []map[string]any{
		{"type": "user", "uuid": "u1", "timestamp": at, "message": map[string]any{"role": "user", "content": prompt}},
		{"type": "assistant", "uuid": "a1", "timestamp": at, "message": map[string]any{"role": "assistant", "stop_reason": "end_turn", "content": []any{map[string]any{"type": "text", "text": answer}}}},
	} {
		line, err := json.Marshal(record)
		if err != nil {
			m.t.Fatal(err)
		}
		lines = append(append(lines, line...), '\n')
	}
	if err := os.WriteFile(path, lines, 0o600); err != nil {
		m.t.Fatal(err)
	}
	for _, event := range []map[string]any{
		{"hook_event_name": "SessionStart", "source": "startup"},
		{"hook_event_name": "UserPromptSubmit", "prompt": prompt},
		{"hook_event_name": "Stop"},
	} {
		event["session_id"], event["transcript_path"] = "sim", path
		data, err := json.Marshal(event)
		if err != nil {
			m.t.Fatal(err)
		}
		hook := m.command("agent-hook", "claude-code", "--session", "web", "--window", window)
		hook.Stdin = strings.NewReader(string(data))
		if out, err := hook.CombinedOutput(); err != nil {
			m.t.Fatalf("agent-hook %s: %v\n%s", event["hook_event_name"], err, out)
		}
	}
}

var publicKey = regexp.MustCompile(`public key: (ssh-ed25519 \S+)`)

func keyOf(a *App) string {
	a.t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		if found := publicKey.FindAllStringSubmatch(a.Log(), -1); found != nil {
			return found[len(found)-1][1]
		}
	}
	a.t.Fatal("the app does not name its key in 10 seconds")
	return ""
}

func pictures() string { return strings.ToLower(cmp.Or(os.Getenv("TUIOS_SIM"), "program")) }

func connect(a *App, m *machine) {
	a.t.Helper()
	saved, err := json.Marshal([]map[string]string{{"name": "devbox", "addr": m.listen(keyOf(a)), "user": "qa", "command": "tuios", "device": "phone"}})
	if err != nil {
		a.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.Files(), "machines.json"), saved, 0o600); err != nil {
		a.t.Fatal(err)
	}
	a.Launch()
}

// TestTuiosReachesAMachine: the app says what to do first when it knows no
// machine. It keeps its key when it starts again, on iOS in the Keychain and in
// no file. With a machine, it shows the question of an agent there.
func TestTuiosReachesAMachine(t *testing.T) {
	device := pictures()
	a := Start(t)
	a.Look("dark", "large")
	a.See("Connect a machine", time.Minute)
	a.Shot(device + "-first-use")
	key := keyOf(a)
	if _, err := os.Stat(filepath.Join(a.Files(), "id_ed25519")); (err == nil) == (a.device != "") {
		t.Fatalf("the key is in a file: %v", err == nil)
	}

	m := startMachine(t)
	m.run("new-window", "-s", "web", "--no-focus", "retry-policy", "--", "cat")
	m.run("set-agent-state", "needs_input", "-s", "web", "-w", "retry-policy", "--harness", "claude-code", "--kind", "question", "-m", "Which retry policy?")
	connect(a, m)
	a.See("Which retry policy?", time.Minute)
	if again := keyOf(a); again != key {
		t.Fatalf("the key is %q after a new start, and was %q", again, key)
	}
	a.Shot(device + "-home-dark")
	a.Look("light", "large")
	a.Shot(device + "-home-light")
	a.Look("light", "accessibility-large")
	a.Shot(device + "-home-large-text")
	a.Look("dark", "large")

	a.Press("More")
	a.See("over SSH", 10*time.Second)
	a.Shot(device + "-more")
	a.Press("Search all actions")
	a.See("Open files", 10*time.Second)
	a.Fill("Type what you want to do", "race")
	a.Gone("Open files", 10*time.Second)
	a.See("Compare agents", 10*time.Second)
	a.Shot(device + "-search")
}

// TestTuiosTalksToAnAgent: the app learns over SSH that the machine has a
// tuios:// server, and uses it at the next start. Over that link it shows the
// conversation of an agent, and a message from the app comes to its pane.
func TestTuiosTalksToAnAgent(t *testing.T) {
	device := pictures()
	a := Start(t)
	a.Look("dark", "large")
	a.See("Connect a machine", time.Minute)
	m := startMachine(t)
	m.run("new-window", "-s", "web", "--no-focus", "billing-split", "--", "cat")
	m.converse("billing-split", "Move the payments out of the billing package.", "The payments are in a package of their own. All 42 tests pass.")
	m.serve(keyOf(a))
	connect(a, m)
	a.See("billing-split", time.Minute)
	m.until("the app learns the tuios:// server", func() bool {
		data, _ := os.ReadFile(filepath.Join(a.Files(), "machines.json"))
		return strings.Contains(string(data), "\"trp_pin\"")
	})
	a.Launch()
	row := a.Find("a row of billing-split", time.Minute, func(n Node) bool {
		return strings.HasPrefix(n.Label, "billing-split, ") && slices.Contains(n.Actions, "press")
	})
	a.Shot(device + "-home-finished")
	a.Press("More")
	a.See("direct", 10*time.Second)
	a.Press("Home")

	a.Press(row.Label)
	a.See("All 42 tests pass.", 20*time.Second)
	a.Shot(device + "-conversation")
	a.Fill("Message billing-split", "Add a note to the changelog")
	a.Shot(device + "-message")
	a.Press("Send")
	m.until("the message comes to the pane", func() bool {
		out, _ := m.command("capture-pane", "-s", "web", "-w", "billing-split").Output()
		return strings.Contains(string(out), "Add a note to the changelog")
	})
}
