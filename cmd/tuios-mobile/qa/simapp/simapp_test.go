package simapp

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const readFirst = time.Second

const (
	pairID = "simtest1"
	paired = "[hosts.phone]\npair = \"" + pairID + "\"\nallow = [\"list\", \"mail\", \"open\", \"write\", \"respond\"]\n"
	looks  = "[hosts.phone]\npair = \"" + pairID + "\"\nallow = [\"list\"]\n"
	reads  = "[hosts.phone]\npair = \"" + pairID + "\"\nallow = [\"list\", \"mail\", \"open\", \"write\", \"respond\", \"transcripts\"]\n"
	holds  = "[agents.approvals]\nenabled = [\"claude-code\"]\nhold_seconds = 600\n"
)

type machine struct {
	t     *testing.T
	bin   string
	dir   string
	env   []string
	leash io.Closer
}

func startMachine(t *testing.T, config string) *machine {
	t.Helper()
	m := &machine{t: t, dir: filepath.Join(t.TempDir(), "shop"), bin: os.Getenv("TUIOS_BIN")}
	if m.bin == "" {
		m.bin = binary(t, buildTuios)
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
	if err := os.WriteFile(filepath.Join(m.dir, "config", "tuios", "config.toml"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.command("kill-server").Run() })
	m.run("new", "-d", "web")
	return m
}

var (
	buildDir   string
	buildTuios = buildOnce("../../../..", "./cmd/tuios")
	buildHost  = buildOnce("../..", "./devhost")
)

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "simapp-bin")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	buildDir = dir
	code := m.Run()
	if err := os.RemoveAll(dir); err != nil {
		fmt.Fprintln(os.Stderr, err)
		code = 1
	}
	os.Exit(code)
}

func buildOnce(module, pkg string) func() (string, error) {
	return sync.OnceValues(func() (string, error) {
		out := filepath.Join(buildDir, filepath.Base(pkg))
		cmd := exec.Command("go", "build", "-o", out, pkg)
		cmd.Dir = module
		cmd.Env = append(os.Environ(), "GOWORK=off")
		if msg, err := cmd.CombinedOutput(); err != nil {
			return "", fmt.Errorf("build %s: %w\n%s", pkg, err, msg)
		}
		return out, nil
	})
}

func binary(t *testing.T, build func() (string, error)) string {
	t.Helper()
	out, err := build()
	if err != nil {
		t.Fatal(err)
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

func (m *machine) allow(key string) {
	m.t.Helper()
	if err := os.WriteFile(filepath.Join(m.dir, "authorized_keys"), []byte(key+"\n"), 0o600); err != nil {
		m.t.Fatal(err)
	}
}

func (m *machine) listen() string { return m.listenOn("127.0.0.1") }

func (m *machine) listenOn(ip string) string {
	m.t.Helper()
	host := exec.Command(binary(m.t, buildHost), "-dir", m.dir, "-listen", net.JoinHostPort(ip, "0"), "-tuios", m.bin, "-device", "phone", "-pair", pairID, "-leash", "-most", "30m")
	host.Env = m.env
	leash, err := host.StdinPipe()
	if err != nil {
		m.t.Fatal(err)
	}
	m.leash = leash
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

func (m *machine) hook(window string, event map[string]any) *exec.Cmd {
	m.t.Helper()
	data, err := json.Marshal(event)
	if err != nil {
		m.t.Fatal(err)
	}
	cmd := m.command("agent-hook", "claude-code", "--timeout", "20s", "--session", "web", "--window", window)
	cmd.Stdin = strings.NewReader(string(data))
	return cmd
}

func (m *machine) say(window, event string, more, record map[string]any) {
	m.t.Helper()
	path := filepath.Join(m.dir, ".claude", "projects", "web", window+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		m.t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		m.t.Fatal(err)
	}
	if record != nil {
		record["uuid"], record["timestamp"] = fmt.Sprintf("%s-%d", event, time.Now().UnixNano()), time.Now().UTC().Format(time.RFC3339)
		err = json.NewEncoder(f).Encode(record)
	}
	if err := errors.Join(err, f.Close()); err != nil {
		m.t.Fatal(err)
	}
	all := map[string]any{"hook_event_name": event, "session_id": window, "transcript_path": path}
	maps.Copy(all, more)
	if out, err := m.hook(window, all).CombinedOutput(); err != nil {
		m.t.Fatalf("agent-hook %s: %v\n%s", event, err, out)
	}
}

func (m *machine) prompt(window, words string) {
	m.t.Helper()
	m.say(window, "SessionStart", map[string]any{"source": "startup"}, nil)
	m.say(window, "UserPromptSubmit", map[string]any{"prompt": words}, map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": words}})
}

func (m *machine) finish(window, words string) {
	m.t.Helper()
	m.say(window, "Stop", nil, map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "stop_reason": "end_turn", "content": []any{map[string]any{"type": "text", "text": words}}}})
}

func (m *machine) tool(window, name string, input map[string]any, patch []string) {
	m.t.Helper()
	id := fmt.Sprintf("tool-%d", time.Now().UnixNano())
	use := map[string]any{"tool_name": name, "tool_use_id": id, "tool_input": input}
	m.say(window, "PreToolUse", use, map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "tool_use", "id": id, "name": name, "input": input}}}})
	if patch == nil {
		return
	}
	done := map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": id, "content": "ok"}}}}
	if len(patch) > 0 {
		done["toolUseResult"] = map[string]any{"filePath": input["file_path"], "structuredPatch": []any{map[string]any{"oldStart": 1, "newStart": 1, "lines": patch}}}
	}
	m.say(window, "PostToolUse", use, done)
}

func (m *machine) splits(window string) {
	m.t.Helper()
	m.prompt(window, "Split invoices round two times. Fix it.")
	var todos []any
	for i, step := range []string{"Read the invoice code", "Find where it rounds", "Round in one place", "Test old invoices", "Write the tests", "Update the docs", "Run all tests"} {
		todos = append(todos, map[string]any{"content": step, "activeForm": step, "status": []string{"completed", "in_progress", "pending"}[max(0, min(2, i-3))]})
	}
	m.tool(window, "TodoWrite", map[string]any{"todos": todos}, []string{})
	m.say(window, "PreToolUse", map[string]any{"tool_name": "Read", "tool_input": map[string]any{"file_path": "/work/shop/split.go"}},
		map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": "Rounding happens twice. I move it to one place and test old invoices."}}}})
	split := map[string]any{"file_path": "/work/shop/split.go", "old_string": "a", "new_string": "b"}
	m.tool(window, "Edit", split, append(slices.Repeat([]string{"+\tx"}, 128), slices.Repeat([]string{"-\ty"}, 34)...))
	m.tool(window, "Edit", split, nil)
}

func (m *machine) ask(window, command string) chan string {
	m.t.Helper()
	hook := m.hook(window, map[string]any{"hook_event_name": "PermissionRequest", "session_id": window, "cwd": m.dir, "tool_name": "Bash", "tool_input": map[string]any{"command": command}})
	answer := make(chan string, 1)
	go func() {
		out, _ := hook.Output()
		answer <- string(out)
	}()
	return answer
}

func (m *machine) holds(answer chan string) {
	m.t.Helper()
	select {
	case got := <-answer:
		agents, _ := m.command("list-agents", "-s", "web").CombinedOutput()
		m.t.Fatalf("the daemon does not hold the request, its hook ends with %q. The agents:\n%s", got, agents)
	case <-time.After(5 * time.Second):
	}
}

func gets(t *testing.T, answer chan string, want string) {
	t.Helper()
	select {
	case got := <-answer:
		if !strings.Contains(got, want) {
			t.Fatalf("the agent gets %s, want %s", got, want)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the agent gets no answer")
	}
}

type pairing struct {
	link   string
	asks   chan string
	accept func()
	done   chan error
}

func (m *machine) pair(ssh string) *pairing {
	m.t.Helper()
	public, err := exec.Command("ssh-keygen", "-y", "-f", filepath.Join(m.dir, "host_key")).Output()
	if err != nil {
		m.t.Fatal(err)
	}
	host := filepath.Join(m.dir, "host_key.pub")
	if err := os.WriteFile(host, public, 0o600); err != nil {
		m.t.Fatal(err)
	}
	cmd := m.command("pair", "--json", "--accept-local", "--listen", "127.0.0.1:0", "--machine", "devbox", "--allow", "list,mail,open,write,respond",
		"--advertise-ssh", ssh, "--host-key", host, "--authorized-keys", filepath.Join(m.dir, "authorized_keys"), "--command", m.bin)
	in, err := cmd.StdinPipe()
	if err != nil {
		m.t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		m.t.Fatal(err)
	}
	said, err := cmd.StderrPipe()
	if err != nil {
		m.t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		m.t.Fatal(err)
	}
	m.t.Cleanup(func() { _ = cmd.Process.Kill() })
	p := &pairing{asks: make(chan string, 1), done: make(chan error, 1), accept: func() { _, _ = in.Write([]byte("y\n")) }}
	var first struct{ URL string }
	lines := json.NewDecoder(out)
	if err := lines.Decode(&first); err != nil {
		m.t.Fatalf("tuios pair gives no link: %v", err)
	}
	p.link = first.URL
	go func() {
		var words []byte
		buf := make([]byte, 4096)
		for {
			n, err := said.Read(buf)
			words = append(words, buf[:n]...)
			if code := regexp.MustCompile(`\b(\d{3}) ?(\d{3})\b`).FindSubmatch(words); code != nil {
				select {
				case p.asks <- string(code[1]) + " " + string(code[2]):
				default:
				}
			}
			if err != nil {
				break
			}
		}
		p.done <- cmd.Wait()
	}()
	return p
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

func quiet(a *App) {
	a.t.Helper()
	if err := os.WriteFile(filepath.Join(a.Files(), "settings.json"), []byte(`{"Notifications": true, "FitPanes": true, "NotifyAsked": true}`), 0o600); err != nil {
		a.t.Fatal(err)
	}
}

func pressable(n Node) bool { return slices.Contains(n.Actions, "press") }

func reveal(a *App, label, text string) {
	a.t.Helper()
	n := a.Find(strconv.Quote(text)+" or a way to it", 20*time.Second, func(n Node) bool {
		return n.Label == text || strings.HasPrefix(n.Label, label) && pressable(n)
	})
	if n.Label != text {
		a.Press(n.Label)
	}
	a.See(text, 20*time.Second)
}

func join(a *App, m *machine) {
	a.t.Helper()
	m.allow(keyOf(a))
	saved, err := json.Marshal([]map[string]string{{"name": "devbox", "addr": m.listen(), "user": "qa", "command": "tuios", "device": "phone"}})
	if err != nil {
		a.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.Files(), "machines.json"), saved, 0o600); err != nil {
		a.t.Fatal(err)
	}
	a.t.Cleanup(a.failed)
}

func connect(a *App, m *machine) {
	a.t.Helper()
	join(a, m)
	quiet(a)
	a.Launch()
}

func (m *machine) busy(window string) {
	m.t.Helper()
	m.run("new-window", "-s", "web", "--no-focus", window, "--", "sh", "-c", "while sleep 2; do echo at work; done")
}

func firstPage(a *App) {
	a.t.Helper()
	first := a.Find("first page", time.Minute, func(n Node) bool {
		return n.Label == "Terminals and agents" || strings.Contains(n.Label, "Connect a machine")
	})
	if first.Label == "Terminals and agents" {
		a.Press(first.Label)
	}
	a.See("Connect a machine", time.Minute)
}

func open(a *App, window, words string) {
	a.t.Helper()
	a.PressLike(window + ", ")
	a.See(words, 20*time.Second)
}

// TestTuiosReachesAMachine: the app says what to do first when it knows no
// machine. It keeps its key when it starts again, on iOS in the Keychain and in
// no file. With a machine, it shows the question of an agent there.
func TestTuiosReachesAMachine(t *testing.T) {
	device := pictures()
	a := Start(t)
	a.Look("dark", "large")
	firstPage(a)
	a.Shot(device + "-first-use")
	key := keyOf(a)
	if _, err := os.Stat(filepath.Join(a.Files(), "id_ed25519")); (err == nil) == (a.device != "") {
		t.Fatalf("the key is in a file: %v", err == nil)
	}

	m := startMachine(t, paired)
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
	a.Fill("Search", "kanban")
	a.Gone("Open files", 10*time.Second)
	a.See("Open the board", 10*time.Second)
	a.Shot(device + "-search")
}

func named(t *testing.T, app, name string) string {
	t.Helper()
	copied := filepath.Join(t.TempDir(), name+".app")
	for _, c := range [][]string{
		{"cp", "-Rc", app, copied},
		{"plutil", "-replace", "CFBundleDisplayName", "-string", name, filepath.Join(copied, "Info.plist")},
		{"plutil", "-replace", "CFBundleName", "-string", name, filepath.Join(copied, "Info.plist")},
		{"codesign", "--force", "--sign", "-", "--preserve-metadata=entitlements,identifier", copied},
	} {
		if out, err := exec.Command(c[0], c[1:]...).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", c[0], err, out)
		}
	}
	return copied
}

// TestTuiosGoesOverTheTestApp: tuios is installed over the app that had the name
// tuios-test. The machine and the key are there at the first start and at the next.
func TestTuiosGoesOverTheTestApp(t *testing.T) {
	app := os.Getenv("TUIOS_APP")
	if !strings.HasSuffix(app, ".app") {
		t.Skip("only an app for iOS goes over another one")
	}
	t.Setenv("TUIOS_APP", named(t, app, "tuios-test"))
	a := Start(t)
	firstPage(a)
	key := keyOf(a)
	m := startMachine(t, paired)
	m.busy("billing-split")
	m.prompt("billing-split", "Move the payments out of the billing package.")
	connect(a, m)
	a.See("Move the payments out of the billing package.", time.Minute)
	if got := filepath.Base(a.Files()); got != "tuios-test" {
		t.Fatalf("the test app keeps its files in %q", got)
	}
	a.Close()

	a.path = app
	a.simctl("install", a.device, a.path)
	for _, start := range []string{"first", "next"} {
		a.Launch()
		a.See("Move the payments out of the billing package.", time.Minute)
		if got := keyOf(a); got != key {
			t.Fatalf("the key at the %s start is %q, and was %q", start, got, key)
		}
		if got := filepath.Base(a.Files()); got != "tuios" {
			t.Fatalf("at the %s start tuios keeps its files in %q", start, got)
		}
	}
	a.Shot(pictures() + "-over-the-test-app")
}

// TestTuiosTalksToAnAgent: the app learns over SSH that the machine has a
// tuios:// server, and uses it at the next start. Over that link it shows the
// conversation of an agent, and a message from the app comes to its pane.
func TestTuiosTalksToAnAgent(t *testing.T) {
	device := pictures()
	a := Start(t)
	a.Look("dark", "large")
	firstPage(a)
	m := startMachine(t, paired)
	m.run("new-window", "-s", "web", "--no-focus", "billing-split", "--", "cat")
	m.prompt("billing-split", "Move the payments out of the billing package.")
	m.finish("billing-split", "The payments are in a package of their own. All 42 tests pass.")
	m.serve(keyOf(a))
	connect(a, m)
	a.See("billing-split", time.Minute)
	m.until("the app learns the tuios:// server", func() bool {
		data, _ := os.ReadFile(filepath.Join(a.Files(), "machines.json"))
		return strings.Contains(string(data), "\"trp_pin\"")
	})
	a.Launch()
	a.Find("a row of billing-split", time.Minute, func(n Node) bool {
		return strings.HasPrefix(n.Label, "billing-split, ") && slices.Contains(n.Actions, "press")
	})
	a.Shot(device + "-home-finished")
	a.Press("More")
	a.See("direct", 10*time.Second)
	a.Press("Home")

	a.PressLike("billing-split, ")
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

// TestTuiosPairsAndTypesInAPane: the person pastes the link of tuios pair. Both
// sides show one code, and the machine accepts. The app then opens a terminal
// there, and what the person types comes to its shell.
func TestTuiosPairsAndTypesInAPane(t *testing.T) {
	device := pictures()
	a := Start(t)
	a.Look("dark", "large")
	m := startMachine(t, holds)
	keyOf(a)
	quiet(a)
	a.Launch()
	p := m.pair(m.listen())
	a.Press(a.Find("the button to add a machine", time.Minute, func(n Node) bool { return n.Label == "Paste the link" || n.Label == "Scan the code" }).Label)
	a.Fill("Link from tuios pair", p.link)
	a.Shot(device + "-pair-link")
	a.Press("Connect")
	select {
	case code := <-p.asks:
		a.See(code, 20*time.Second)
	case <-time.After(30 * time.Second):
		t.Fatal("tuios pair does not ask")
	}
	a.Shot(device + "-pair-code")
	p.accept()
	a.See("devbox is connected.", 30*time.Second)
	a.Shot(device + "-paired")
	if err := <-p.done; err != nil {
		t.Fatalf("tuios pair: %v", err)
	}
	a.Press("Open Home")
	a.Press("Terminal")
	a.Focus("Terminal ")
	a.Type("echo typed $((40 + 2))", "Enter")
	a.See("typed 42", 20*time.Second)
	a.Shot(device + "-pane")
}

// TestTuiosAnswersARequest: an agent asks to run a command. The person reads the
// whole command, allows it once, and the agent gets this answer.
func TestTuiosAnswersARequest(t *testing.T) {
	device := pictures()
	a := Start(t)
	a.Look("dark", "large")
	firstPage(a)
	m := startMachine(t, paired+holds)
	m.run("new-window", "-s", "web", "--no-focus", "auth-tests", "--", "cat")
	answer := m.ask("auth-tests", "go test ./internal/auth/... -count=1")
	connect(a, m)
	a.See("go test ./internal/auth/... -count=1", time.Minute)
	a.Shot(device + "-request-home")
	reveal(a, "auth-tests, web", "Reject and say why")
	a.Shot(device + "-request")
	time.Sleep(readFirst)
	a.Press("Allow once")
	gets(t, answer, "\"behavior\":\"allow\"")

	a.Press("Terminal")
	a.See("Terminal ", 20*time.Second)
	answer = m.ask("auth-tests", "rm -rf ./cache")
	reveal(a, "auth-tests asks to run a command", "rm -rf ./cache")
	a.Shot(device + "-request-over-pane")
	if n := a.See("Reject and say why", 20*time.Second); pressable(n) && n.Role == "button" {
		a.Press(n.Label)
	}
	time.Sleep(readFirst)
	a.Fill("Reject and say why", "Keep the cache. It took an hour to fill.")
	a.Shot(device + "-reject")
	a.Press("Send")
	gets(t, answer, "Keep the cache. It took an hour to fill.")
}

// TestTuiosShowsWorkOutsideTheApp: when the person leaves the app while an agent
// works, iOS shows a Live Activity. It says when the agent ends, and a touch on
// it opens the agent, from the Lock Screen and from the Dynamic Island.
func TestTuiosShowsWorkOutsideTheApp(t *testing.T) {
	device := pictures()
	a := Start(t)
	a.Look("dark", "large")
	firstPage(a)
	if !a.Robot() {
		t.Skip("only the simulator has Live Activities, and only the robot can touch them")
	}
	m := startMachine(t, paired)
	m.busy("billing-split")
	m.prompt("billing-split", "Move the payments out of the billing package.")
	a.Lock()
	a.System("clean", "Apple Intelligence")
	a.System("home", "")
	added := a.Hears("CoverSheetActivities", "getting added")
	connect(a, m)
	open(a, "billing-split", "Move the payments out")
	says := func(mood string) {
		m.until("the Live Activity says "+mood, func() bool {
			return strings.Contains(a.Log(), "live card: "+mood)
		})
		time.Sleep(2 * time.Second)
	}
	opened := func(words string) {
		a.See(words, 30*time.Second)
		if !strings.Contains(a.Log(), "open tuios://live") {
			t.Fatal("the touch on the card did not open its agent")
		}
	}
	says("works")
	a.Lock()
	took, ok := added(90 * time.Second)
	t.Logf("iOS adds the card to the Lock Screen: %t, %.1f s after the lock", ok, took.Seconds())
	a.System("find", "billing-split")
	a.System("find", "At work")
	a.System("hides", "Move the payments")
	time.Sleep(2 * time.Second)
	a.Snap(device + "-live-works")
	m.finish("billing-split", "All 42 tests pass.")
	says("ended")
	a.System("find", "billing-split is done")
	a.Snap(device + "-live-ended")
	a.System("open", "billing-split is done")
	opened("All 42 tests pass.")
	if !strings.HasPrefix(device, "iphone") {
		return
	}

	a.Launch()
	m.prompt("billing-split", "Now write the changelog.")
	open(a, "billing-split", "Now write the changelog.")
	says("works")
	a.System("home", "")
	time.Sleep(2 * time.Second)
	a.Snap(device + "-island-works")
	a.System("island", "hold")
	time.Sleep(time.Second)
	a.Snap(device + "-island-large")
	a.System("home", "")
	time.Sleep(time.Second)
	a.System("island", "tap")
	opened("Now write the changelog.")

	a.System("lock", "")
	time.Sleep(3 * time.Second)
	a.Snap(device + "-live-dimmed")
	a.System("find", "Since ")
}

func unasked(t *testing.T) *App {
	t.Helper()
	const said = "notify: the system says "
	for range 3 {
		a := Start(t)
		a.Look("dark", "large")
		firstPage(a)
		for end := time.Now().Add(10 * time.Second); a.device != "" && !strings.Contains(a.Log(), said); time.Sleep(200 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("iOS does not say in 10 seconds if the app may show messages")
			}
		}
		if a.device == "" || strings.Contains(a.Log(), said+"not determined") {
			return a
		}
		t.Log("iOS still knows the answer for the app of the last run, so the app starts as new again")
	}
	t.Fatal("iOS keeps the answer of the last run")
	return nil
}

func allows(a *App, look string) {
	a.t.Helper()
	a.Launch()
	a.See("Get a message when an agent needs you?", time.Minute)
	a.Press("Turn on")
	a.System("tap", "Allow")
	a.Press("More")
	a.See("Notifications, On", 20*time.Second)
	prefers(a, map[string]any{"Lock": map[string]any{"show": 1}, "live_card_look": look})
}

func prefers(a *App, more map[string]any) {
	a.t.Helper()
	a.Close()
	path := filepath.Join(a.Files(), "settings.json")
	set := map[string]any{}
	if data, err := os.ReadFile(path); err == nil && json.Unmarshal(data, &set) != nil {
		a.t.Fatal("the settings of the app are no JSON")
	}
	maps.Copy(set, more)
	data, _ := json.Marshal(set)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		a.t.Fatal(err)
	}
	a.Launch()
}

// TestTuiosDrawsEachLook: three real agents on the Lock Screen in the look that the
// person chose, at work and when one asks. The list has its head in both.
func TestTuiosDrawsEachLook(t *testing.T) {
	device := pictures()
	a := unasked(t)
	if !a.Robot() {
		t.Skip("only the simulator has Live Activities, and only the robot can touch them")
	}
	m := startMachine(t, reads+holds)
	m.busy("docs-site")
	m.busy("flaky-login")
	m.busy("billing-split")
	begin := func() {
		m.splits("billing-split")
		time.Sleep(time.Second)
		m.prompt("docs-site", "Check all links.")
		m.tool("docs-site", "Bash", map[string]any{"command": "make links"}, nil)
		time.Sleep(time.Second)
		m.prompt("flaky-login", "Find why the login test fails.")
		m.tool("flaky-login", "Read", map[string]any{"file_path": "/work/shop/session_test.go"}, nil)
	}
	begin()
	join(a, m)
	allows(a, "list")
	for i, x := range []struct{ look, works, asks string }{
		{"list", "3 agents at work", "1 needs you"},
		{"tilly", "Rounding happens twice", "Run this command?"},
		{"task", "Step 5 of 7, Write the tests", "Run this command?"},
	} {
		if i > 0 {
			prefers(a, map[string]any{"live_card_look": x.look})
		}
		for _, agent := range []struct{ name, words string }{{"docs-site", "Check all links"}, {"flaky-login", "Find why"}, {"billing-split", "Rounding happens twice"}} {
			open(a, agent.name, agent.words)
			time.Sleep(time.Second)
			if nodes, _ := a.Screen(); slices.ContainsFunc(nodes, func(n Node) bool { return n.Label == "Back" && pressable(n) }) {
				a.Press("Back")
			}
		}
		open(a, "billing-split", "Rounding happens twice")
		time.Sleep(2 * time.Second)
		a.Lock()
		a.System("find", x.works)
		a.System("answer", "Allow Live Activities")
		time.Sleep(2 * time.Second)
		a.Snap(device + "-look-" + x.look + "-works")
		got := m.ask("billing-split", "git push origin billing-split")
		m.holds(got)
		a.System("find", x.asks)
		a.System("find", "git push origin billing-split")
		time.Sleep(time.Second)
		a.System("hides", "billing-split: Run this command?")
		a.Snap(device + "-look-" + x.look + "-asks")
		a.System("tap", "Reject")
		gets(t, got, "\"behavior\":\"deny\"")
		if i < 2 {
			begin()
			a.System("open", "billing-split")
		}
	}
}

// TestTuiosAnswersOnTheCard: the card on the Lock Screen shows the plan of a real
// agent and its question, and calls the person. Notifications are on in tuios, but iOS
// has not allowed them, so only the card can call. Reject on the
// card comes to the agent, and so does Allow, also when the app is closed: iOS starts
// it for the press.
func TestTuiosAnswersOnTheCard(t *testing.T) {
	device := pictures()
	a := Start(t)
	a.Look("dark", "large")
	firstPage(a)
	if !a.Robot() {
		t.Skip("only the simulator has Live Activities, and only the robot can touch them")
	}
	m := startMachine(t, reads+holds)
	m.busy("billing-split")
	m.splits("billing-split")
	connect(a, m)
	a.See("billing-split", time.Minute)
	prefers(a, map[string]any{"Notifications": true, "Lock": map[string]any{"show": 1}})
	open(a, "billing-split", "Rounding happens twice")
	works := func() {
		m.until("the Live Activity starts", func() bool { return strings.Contains(a.Log(), "live card: works") })
	}
	works()
	time.Sleep(2 * time.Second)
	a.Lock()
	a.System("find", "Step 5 of 7, Write the tests")
	a.System("answer", "Allow Live Activities")
	time.Sleep(2 * time.Second)
	a.Snap(device + "-card-works")

	got := m.ask("billing-split", "git push origin billing-split")
	m.holds(got)
	a.System("find", "git push origin billing-split")
	if n := strings.Count(a.Log(), "live card: calls the person"); n != 1 {
		t.Fatalf("the card calls the person %d times for one question", n)
	}
	time.Sleep(time.Second)
	a.System("hides", "billing-split: Run this command?")
	a.Snap(device + "-card-asks")
	a.System("tap", "Reject")
	gets(t, got, "\"behavior\":\"deny\"")
	a.System("find", "Rejected")
	a.Snap(device + "-card-rejected")

	a.System("open", "billing-split")
	m.tool("billing-split", "Edit", map[string]any{"file_path": "/work/shop/split.go", "old_string": "a", "new_string": "b"}, nil)
	time.Sleep(3 * time.Second)
	a.Lock()
	got = m.ask("billing-split", "go test ./internal/billing/... -count=1")
	m.holds(got)
	a.System("find", "go test ./internal/billing/... -count=1")
	a.Close()
	time.Sleep(2 * time.Second)
	a.System("tap", "Allow once")
	gets(t, got, "\"behavior\":\"allow\"")
	a.System("find", "Allowed")
	a.Snap(device + "-card-closed-app")
}

// TestTuiosAsksForNotifications: iOS asks for notifications only after the person
// turns them on, also when an agent waits for an answer at the start, and that
// question gets no banner then. After a refusal the app says that they are blocked. When iOS
// allows them, a request comes to the Lock Screen, and a touch opens it.
func TestTuiosAsksForNotifications(t *testing.T) {
	device := pictures()
	for _, answer := range []string{"Don’t Allow", "Allow"} {
		t.Run(answer, func(t *testing.T) {
			a := unasked(t)
			if !a.Robot() {
				t.Skip("only the robot can answer iOS")
			}
			m := startMachine(t, paired+holds)
			m.busy("billing-split")
			m.run("new-window", "-s", "web", "--no-focus", "auth-tests", "--", "cat")
			m.prompt("billing-split", "Move the payments out of the billing package.")
			m.prompt("auth-tests", "Run the tests of the auth package.")
			old := m.ask("auth-tests", "go vet ./internal/auth/...")
			m.holds(old)
			join(a, m)
			a.Launch()
			a.See("Get a message when an agent needs you?", time.Minute)
			time.Sleep(readFirst)
			a.System("hides", "Would Like to Send")
			a.Shot(device + "-notify-offer")
			a.Press("Turn on")
			a.System("find", "Would Like to Send")
			a.Press("More")
			a.See("Notifications, On", 20*time.Second)
			a.System("tap", answer)
			if answer != "Allow" {
				a.See("Notifications, Blocked", 20*time.Second)
				return
			}
			a.See("Notifications, On", 20*time.Second)
			for range 5 {
				a.System("hides", "auth-tests asks")
				time.Sleep(time.Second)
			}
			if strings.Contains(a.Log(), "silent false") {
				t.Fatal("a question that was open already goes out as a new message")
			}
			a.Press("Home")
			a.Press("Reject")
			gets(t, old, "\"behavior\":\"deny\"")
			open(a, "billing-split", "Move the payments out")
			a.System("lock", "")
			got := m.ask("auth-tests", "go test ./internal/auth/... -count=1")
			m.holds(got)
			a.System("lock", "")
			a.System("find", "auth-tests")
			a.System("hides", "go test")
			a.Snap(device + "-notification")
			a.System("open", "auth-tests")
			a.See("Reject and say why", 30*time.Second)
			time.Sleep(readFirst)
			a.Press("Allow once")
			gets(t, got, "\"behavior\":\"allow\"")

			a.Press("Home")
			open(a, "billing-split", "Move the payments out")
			a.System("lock", "")
			got = m.ask("auth-tests", "go vet ./internal/auth/...")
			m.holds(got)
			a.Close()
			a.System("lock", "")
			a.System("open", "auth-tests")
			a.System("see", "Reject and say why")
			a.Snap(device + "-notification-opens")
			time.Sleep(readFirst)
			a.System("touch", "Allow once")
			gets(t, got, "\"behavior\":\"allow\"")
		})
	}
}
