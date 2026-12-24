package droid

import (
	"bufio"
	"cmp"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// machine is a tuios daemon with folders of its own, and an SSH server that
// lets the app in.
type machine struct {
	// t is the step that runs now, whole the test that the machine lives for.
	t     testing.TB
	whole testing.TB

	bin string
	dir string
	env []string

	port   string
	unplug func()
}

func startMachine(t testing.TB) *machine {
	t.Helper()
	m := &machine{t: t, whole: t, dir: t.TempDir(), bin: os.Getenv("TUIOS_BIN")}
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
	agents := filepath.Join(m.dir, "agents")
	m.write("agents/claude", standInAgent)
	if err := os.Chmod(filepath.Join(agents, "claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	m.env = append(m.env, "SHELL=/bin/sh", "PS1=$ ", "XDG_RUNTIME_DIR="+run, "HOME="+m.dir, "PATH="+agents+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, name := range []string{"config", "state", "cache", "data"} {
		m.env = append(m.env, "XDG_"+strings.ToUpper(name)+"_HOME="+filepath.Join(m.dir, name))
	}
	if err := os.MkdirAll(filepath.Join(m.dir, "config", "tuios"), 0o700); err != nil {
		t.Fatal(err)
	}
	config := `[agents.approvals]
enabled = ["claude-code"]
hold_seconds = 600
`
	if err := os.WriteFile(filepath.Join(m.dir, "config", "tuios", "config.toml"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.command("kill-server").Run() })
	m.write("shop/main.go", "package main\n\nfunc main() {\n\tprintln(\"hello\")\n}\n")
	kinds(m, "shop/kinds")
	for _, args := range [][]string{{"init", "-q"}, {"add", "main.go"}} {
		git := exec.Command("git", args...)
		git.Dir = filepath.Join(m.dir, "shop")
		if out, err := git.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", args[0], err, out)
		}
	}
	project := m.command("new", "-d", "shop")
	project.Dir = filepath.Join(m.dir, "shop")
	if out, err := project.CombinedOutput(); err != nil {
		t.Fatalf("tuios new: %v\n%s", err, out)
	}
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

// pairing is a tuios pair that waits for a device.
type pairing struct {
	link   string
	in     io.WriteCloser
	asked  chan string
	paired chan error
}

var checkCode = regexp.MustCompile(`Check: (\d{6})`)

// pair runs tuios pair on the machine. reach gives the address that the device
// has for a port here. The machine must listen.
func (m *machine) pair(reach func(port string) string) *pairing {
	m.t.Helper()
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		m.t.Fatal(err)
	}
	at := free.Addr().(*net.TCPAddr).String()
	_, port, _ := net.SplitHostPort(at)
	_ = free.Close()
	cmd := m.command("pair", "--json", "--accept-local", "--listen", at, "--advertise-pair", net.JoinHostPort(reach(port), port), "--advertise-ssh", net.JoinHostPort(reach(m.port), m.port),
		"--host-key", filepath.Join(m.dir, "host_key.pub"), "--authorized-keys", filepath.Join(m.dir, "authorized_keys"), "--command", m.bin,
		"--name", "phone", "--machine", "studio", "--allow", "list,mail,open,write,respond,files")
	p := &pairing{asked: make(chan string, 1), paired: make(chan error, 1)}
	if p.in, err = cmd.StdinPipe(); err != nil {
		m.t.Fatal(err)
	}
	said, err := cmd.StdoutPipe()
	if err != nil {
		m.t.Fatal(err)
	}
	asks, err := cmd.StderrPipe()
	if err != nil {
		m.t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		m.t.Fatal(err)
	}
	m.whole.Cleanup(func() { _ = cmd.Process.Kill() })
	var first struct{ URL string }
	if err := json.NewDecoder(said).Decode(&first); err != nil || first.URL == "" {
		rest, _ := io.ReadAll(asks)
		m.t.Fatalf("tuios pair shows no link: %v\n%s", err, rest)
	}
	p.link = first.URL
	go func() {
		lines := bufio.NewScanner(asks)
		for lines.Scan() {
			if found := checkCode.FindStringSubmatch(lines.Text()); found != nil {
				p.asked <- found[1]
			}
		}
		p.paired <- cmd.Wait()
	}()
	return p
}

// accept waits until the device asks, lets it in and returns the code that the
// machine shows.
func (p *pairing) accept(t testing.TB, look func()) string {
	t.Helper()
	select {
	case code := <-p.asked:
		look()
		if _, err := io.WriteString(p.in, "y\n"); err != nil {
			t.Fatal(err)
		}
		if err := <-p.paired; err != nil {
			t.Fatalf("tuios pair: %v", err)
		}
		return code
	case err := <-p.paired:
		t.Fatalf("tuios pair ends before the device asks: %v", err)
	case <-time.After(30 * time.Second):
		t.Fatal("the device does not ask to pair in 30 seconds")
	}
	return ""
}

var allowLine = regexp.MustCompile(`(?m)^allow = .*$`)

// allow gives the paired device every right.
func (m *machine) allow() {
	m.t.Helper()
	file := filepath.Join(m.dir, "config", "tuios", "config.toml")
	old, err := os.ReadFile(file)
	if err != nil {
		m.t.Fatal(err)
	}
	all := allowLine.ReplaceAllString(string(old), `allow = ["list", "mail", "open", "preview", "write", "respond", "files", "transcripts"]`+"\n"+`files_roots = ["`+m.dir+`"]`)
	if all == string(old) {
		m.t.Fatalf("no rights of a device in\n%s", old)
	}
	if err := os.WriteFile(file, []byte(all), 0o600); err != nil {
		m.t.Fatal(err)
	}
	m.run("config", "apply")
}

// listen starts the SSH server and returns its port. After unplug it starts
// again on the same port.
func (m *machine) listen() string {
	m.t.Helper()
	bin := os.Getenv("TUIOS_DEVHOST")
	if bin == "" {
		bin = m.build("../..", "./devhost")
	}
	host := exec.Command(bin, "-dir", m.dir, "-listen", "127.0.0.1:"+cmp.Or(m.port, "0"), "-tuios", m.bin)
	host.Env = m.env
	out, err := host.StderrPipe()
	if err != nil {
		m.t.Fatal(err)
	}
	if err := host.Start(); err != nil {
		m.t.Fatal(err)
	}
	m.unplug = sync.OnceFunc(func() {
		_ = host.Process.Kill()
		_ = host.Wait()
	})
	m.whole.Cleanup(m.unplug)
	lines := bufio.NewScanner(out)
	for lines.Scan() {
		if found := regexp.MustCompile(`listening on \S+:(\d+),`).FindStringSubmatch(lines.Text()); found != nil {
			go func() {
				for lines.Scan() {
				}
			}()
			m.port = found[1]
			return m.port
		}
	}
	m.t.Fatal("the SSH server does not start")
	return ""
}

// standInAgent is a program that looks like an agent: it repeats what it reads.
const standInAgent = `#!/bin/sh
if [ "$1" = auth ]; then echo '{"loggedIn": true}'; exit 0; fi
bar=$(printf '%40s' '' | sed 's/ /─/g')
box() { printf '%s\n❯ \n%s\n' "$bar" "$bar"; }
echo "agent in $(pwd)"
box
while read -r line; do echo "got $line"; box; done
`

const agentWords = "Answer %d. The **retry** stops after `3` tries.\n\n```go\nfor i := range 3 {\n\ttry(i)\n}\n```\n\n- one\n- two"

func (m *machine) write(name, text string) {
	m.t.Helper()
	file := filepath.Join(m.dir, name)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		m.t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		m.t.Fatal(err)
	}
}

type pane struct {
	ID   string `json:"window_id"`
	Name string `json:"display_name"`
}

func (m *machine) panes() []pane {
	m.t.Helper()
	var got struct{ Windows []pane }
	if err := json.Unmarshal([]byte(m.run("list-windows", "-s", "shop", "--json")), &got); err != nil {
		m.t.Fatal(err)
	}
	return got.Windows
}

func (m *machine) has(name string) bool { return m.id(name) != "" }

func (m *machine) id(name string) string {
	m.t.Helper()
	all := m.panes()
	if i := slices.IndexFunc(all, func(p pane) bool { return p.Name == name }); i >= 0 {
		return all[i].ID
	}
	return ""
}

// open adds a pane that runs a command, or a shell without one. It does nothing
// when the pane is there.
func (m *machine) open(name string, command ...string) {
	m.t.Helper()
	if m.has(name) {
		return
	}
	args := []string{"new-window", "-s", "shop", "--no-focus", name}
	if len(command) > 0 {
		args = append(append(args, "--"), command...)
	}
	m.run(args...)
}

func (m *machine) screen(name string) string {
	out, _ := m.command("capture-pane", "-s", "shop", "-w", name).CombinedOutput()
	return string(out)
}

func (m *machine) agent(name, state, kind, words string) {
	m.t.Helper()
	args := []string{"set-agent-state", state, "-s", "shop", "-w", name, "--harness", "claude-code", "-m", words}
	if kind != "" {
		args = append(args, "--kind", kind)
	}
	m.run(args...)
}

// asks runs an agent whose hook asks to run a command. The answer goes to the
// file answer-NAME.json.
func (m *machine) asks(name, command string) {
	m.t.Helper()
	question, err := json.Marshal(map[string]any{"hook_event_name": "PermissionRequest", "session_id": name, "cwd": "/tmp", "tool_name": "Bash", "tool_input": map[string]any{"command": command}})
	if err != nil {
		m.t.Fatal(err)
	}
	m.write("ask-"+name+".json", string(question))
	m.write("ask.sh", "cd '"+m.dir+"' && TUIOS_AGENT=claude-code '"+m.bin+"' agent-hook claude-code <ask-$1.json >answer-$1.tmp 2>&1\nmv answer-$1.tmp answer-$1.json\nsleep 900\n")
	m.open(name, "sh", filepath.Join(m.dir, "ask.sh"), name)
}

func (m *machine) answer(name string, within time.Duration) string {
	for end := time.Now().Add(within); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if out, err := os.ReadFile(filepath.Join(m.dir, "answer-"+name+".json")); err == nil {
			return string(out)
		}
	}
	return ""
}

// talks gives a pane the conversation of an agent.
func (m *machine) talks(name string, turns int) {
	m.t.Helper()
	var file strings.Builder
	add := func(role string, content ...map[string]any) {
		line, err := json.Marshal(map[string]any{"type": role, "message": map[string]any{"role": role, "content": content}, "uuid": rand.Text(), "timestamp": time.Now().UTC().Format(time.RFC3339)})
		if err != nil {
			m.t.Fatal(err)
		}
		file.Write(append(line, '\n'))
	}
	text := func(s string) map[string]any { return map[string]any{"type": "text", "text": s} }
	for i := range turns {
		id := fmt.Sprintf("tool%d", i)
		add("user", text(fmt.Sprintf("Question %d: why does the retry fail?", i+1)))
		add("assistant", text(fmt.Sprintf(agentWords, i+1)), map[string]any{"type": "tool_use", "id": id, "name": "Bash", "input": map[string]any{"command": "go test ./..."}})
		add("user", map[string]any{"type": "tool_result", "tool_use_id": id, "content": "ok"})
	}
	const folder = ".claude/projects/shop/"
	m.write(folder+name+".jsonl", file.String())
	payload, err := json.Marshal(map[string]any{"hook_event_name": "SessionStart", "session_id": name, "transcript_path": filepath.Join(m.dir, folder+name+".jsonl"), "source": "startup"})
	if err != nil {
		m.t.Fatal(err)
	}
	hook := m.command("agent-hook", "claude-code", "--session", "shop", "--window", m.id(name))
	hook.Stdin = strings.NewReader(string(payload))
	if out, err := hook.CombinedOutput(); err != nil {
		m.t.Fatalf("agent-hook: %v\n%s", err, out)
	}
}
