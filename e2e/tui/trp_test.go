package tuie2e

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/testknob"
	"github.com/Gaurav-Gosain/tuitest"
)

type trpServer struct {
	pin  string
	node string
	port int
	pid  int
	log  string
	base string
}

func (s trpServer) uri(path string) string {
	return "tuios://127.0.0.1:" + strconv.Itoa(s.port) + path
}

func trpKey(t *testing.T, base string) string {
	t.Helper()
	dir := filepath.Join(xdgDir(base, "HOME"), ".ssh")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	key := filepath.Join(dir, "id_ed25519")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "trp-e2e", "-f", key).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v: %s", err, out)
	}
	pub, err := os.ReadFile(key + ".pub")
	if err != nil {
		t.Fatalf("read the public key: %v", err)
	}
	return string(pub)
}

func trpAuthorize(t *testing.T, base, pub string) {
	t.Helper()
	dir := filepath.Join(xdgDir(base, "HOME"), ".ssh")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	f, err := os.OpenFile(filepath.Join(dir, "authorized_keys"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatalf("open authorized_keys: %v", err)
	}
	defer f.Close()
	if _, err := f.WriteString(pub); err != nil {
		t.Fatalf("write authorized_keys: %v", err)
	}
}

func trpEnv(base string, extra ...string) []string {
	env := append(os.Environ(), "SHELL=/bin/sh", "SSH_AUTH_SOCK=")
	for _, key := range xdgKeys {
		env = append(env, key+"="+xdgDir(base, key))
	}
	return withKnobs(append(env, extra...))
}

func trpCLI(t *testing.T, base string, extra []string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command(tuiosBin, args...)
	cmd.Dir = workDirIn(t, base)
	cmd.Env = trpEnv(base, extra...)
	ownTuiosEnvGuard(t, cmd.Env)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func startTRPServer(t *testing.T, base string, args ...string) trpServer {
	t.Helper()
	return startTRPServerEnv(t, base, nil, args...)
}

func startTRPServerEnv(t *testing.T, base string, env []string, args ...string) trpServer {
	t.Helper()
	logPath := filepath.Join(t.TempDir(), "trp-server.log")
	logFile, err := os.Create(logPath)
	if err != nil {
		t.Fatalf("create the server log: %v", err)
	}
	cmd := exec.Command(tuiosBin, append([]string{"server", "--listen", "127.0.0.1:0"}, args...)...)
	cmd.Dir = workDirIn(t, base)
	cmd.Env = trpEnv(base, env...)
	cmd.Stdout, cmd.Stderr = logFile, logFile
	if err := cmd.Start(); err != nil {
		t.Fatalf("start tuios server: %v", err)
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	t.Cleanup(func() {
		_ = cmd.Process.Signal(os.Interrupt)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			_ = cmd.Process.Kill()
			<-done
		}
		_ = logFile.Close()
		if t.Failed() {
			b, _ := os.ReadFile(logPath)
			t.Logf("the TRP server log:\n%s", b)
		}
	})
	infoPath := filepath.Join(xdgDir(base, "XDG_STATE_HOME"), "tuios", "trp", "server.json")
	var s trpServer
	waitUntil(t, "tuios server --listen never wrote its pin and port", bootTimeout, func() (bool, string) {
		b, err := os.ReadFile(infoPath)
		if err != nil || json.Unmarshal(b, &s) != nil || s.port == 0 {
			log, _ := os.ReadFile(logPath)
			return false, string(log)
		}
		return true, ""
	})
	s.log, s.base = logPath, base
	return s
}

func (s *trpServer) UnmarshalJSON(b []byte) error {
	var v struct {
		Pin  string `json:"pin"`
		Node string `json:"node"`
		Port int    `json:"port"`
		PID  int    `json:"pid"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	s.pin, s.node, s.port, s.pid = v.Pin, v.Node, v.Port, v.PID
	return nil
}

func fileHash(t *testing.T, path string) string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func writeRandomFile(t *testing.T, path string, size int64) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create %s: %v", path, err)
	}
	defer f.Close()
	seed := sha256.Sum256([]byte(path))
	block := make([]byte, 1<<20)
	for written := int64(0); written < size; written += int64(len(block)) {
		for i := 0; i < len(block); i += len(seed) {
			seed = sha256.Sum256(seed[:])
			copy(block[i:], seed[:])
		}
		if _, err := f.Write(block[:min(int64(len(block)), size-written)]); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}
}

var trpPaneSize = regexp.MustCompile(`SZ:(\d+) (\d+):END`)

func lastPaneSize(s string) string {
	m := trpPaneSize.FindAllStringSubmatch(s, -1)
	if len(m) == 0 {
		return ""
	}
	return m[len(m)-1][1] + "x" + m[len(m)-1][2]
}

func trpReadLog(path string) string {
	b, _ := os.ReadFile(path)
	return string(b)
}

// TestTRPCarriesAFullClient runs a client on one machine against the daemon of
// another, over TRP on localhost: verbs, a full attach with input and resize,
// a copy of 100 MB each way, and a cut of the connection that the client
// lives through with no output lost.
//
// What it must do, and how each check could pass wrongly:
//   - Verbs reach the far daemon unchanged. new-window over TRP is then read
//     with list-windows on the far machine itself, so a verb that the client
//     answered locally fails it. An error keeps the daemon's code.
//   - The attach draws the far session and its input reaches the far shell:
//     the shell computes the marker, so the echo of the keys cannot pass.
//   - A resize reaches the far pane: stty size in the far shell changes.
//   - cp moves the bytes: the SHA-256 of each copy matches the source.
//   - The cut is real: the output written while the link is down is on the
//     far pane and not on this client until the link is back. The client
//     then shows every write of it in order, which a resume that dropped or
//     reordered a part of the output does not.
//   - The server resumed the session, it did not make a new one.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "TRP"):
//   - with the server serving each pane from the end of its ring on resume,
//     in place of the offset the client gave in Hello, the test fails at "the
//     output written during the cut".
func TestTRPCarriesAFullClient(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	base := t.TempDir()
	remote := remoteMachine(t)
	killDaemon(t, base)
	trpAuthorize(t, remote, trpKey(t, base))
	if out, err := tuiosCLI(t, remote, "new", "work", "--detach"); err != nil {
		t.Fatalf("create the far session: %v: %s", err, out)
	}
	srv := startTRPServer(t, remote)

	out, err := trpCLI(t, base, nil, "connect", "--pin", srv.pin, srv.uri(""), "--call", "list-sessions")
	if err != nil || !strings.Contains(out, `"name":"work"`) || !strings.Contains(out, `"window_count"`) {
		t.Fatalf("ASSERTION: list-sessions over TRP is not the far daemon's result: %v: %s", err, out)
	}
	if out, err := trpCLI(t, base, nil, "connect", srv.uri(""), "--call", "new-window", "--params", `{"session":"work","name":"over-trp"}`); err != nil {
		t.Fatalf("ASSERTION: new-window over TRP with the kept pin: %v: %s", err, out)
	}
	if out, _ := tuiosCLI(t, remote, "call", "list-windows", `{"session":"work"}`); !strings.Contains(out, `"over-trp"`) {
		t.Fatalf("ASSERTION: the params of a verb over TRP did not reach the far daemon: %s", out)
	}
	out, err = trpCLI(t, base, nil, "connect", srv.uri(""), "--call", "list-windows", "--params", `{"session":"no-such-session"}`)
	if err == nil || !strings.Contains(out, "session_not_found") {
		t.Fatalf("ASSERTION: a daemon error over TRP lost its code: %v: %s", err, out)
	}

	src := filepath.Join(t.TempDir(), "big.bin")
	writeRandomFile(t, src, 100<<20)
	want := fileHash(t, src)
	if out, err := trpCLI(t, base, nil, "cp", src, srv.uri("/big-up.bin")); err != nil {
		t.Fatalf("ASSERTION: cp to the far machine over TRP: %v: %s", err, out)
	} else {
		t.Logf("upload: %s", strings.TrimSpace(out))
	}
	if got := fileHash(t, filepath.Join(xdgDir(remote, "HOME"), "big-up.bin")); got != want {
		t.Fatalf("ASSERTION: the uploaded file differs: %s, want %s", got, want)
	}
	down := filepath.Join(t.TempDir(), "big-down.bin")
	if out, err := trpCLI(t, base, nil, "cp", srv.uri("/big-up.bin"), down); err != nil {
		t.Fatalf("ASSERTION: cp from the far machine over TRP: %v: %s", err, out)
	} else {
		t.Logf("download: %s", strings.TrimSpace(out))
	}
	if got := fileHash(t, down); got != want {
		t.Fatalf("ASSERTION: the downloaded file differs: %s, want %s", got, want)
	}

	knobs := t.TempDir()
	cut, hold := filepath.Join(knobs, "cut"), filepath.Join(knobs, "hold")
	clientLog := filepath.Join(knobs, "client.log")
	term := startIn(t, base, startOpts{
		args: []string{"connect", srv.uri("/work"), "--log", clientLog},
		env:  []string{testknob.Env + "=trp_cut=" + cut + ",trp_hold=" + hold, "SSH_AUTH_SOCK="},
	})
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return strings.Contains(s.Text(), "╰──")
	}, bootTimeout); err != nil {
		t.Fatalf("ASSERTION: the client never drew the far session: %v\n%s\n%s", err, term.Snapshot(), trpReadLog(clientLog))
	}
	if out, _ := tuiosCLI(t, base, "ls"); strings.Contains(out, "work") {
		t.Fatalf("ASSERTION: this machine's daemon holds the session, so the attach did not go over TRP:\n%s", out)
	}
	if err := term.SendKeys("echo TRP-$((6*7))\r"); err != nil {
		t.Fatalf("type into the far shell: %v", err)
	}
	if err := term.WaitForText("TRP-42", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: input over TRP never reached the far shell: %v\n%s", err, term.Snapshot())
	}

	if err := term.SendKeys("clear; echo SZ:$(stty size):END\r"); err != nil {
		t.Fatalf("type stty: %v", err)
	}
	var before string
	waitUntil(t, "the far shell never printed its size", uiTimeout, func() (bool, string) {
		before = lastPaneSize(term.Screen().Text())
		return before != "", term.Snapshot()
	})
	if err := term.Resize(100, 30); err != nil {
		t.Fatalf("resize the client: %v", err)
	}
	waitUntil(t, "a resize of the client never reached the far pane", uiTimeout, func() (bool, string) {
		if lastPaneSize(term.Screen().Text()) != before {
			return true, ""
		}
		_ = term.SendKeys("clear; echo SZ:$(stty size):END\r")
		return false, term.Snapshot()
	})

	trigger, ran, waiting := filepath.Join(knobs, "go"), filepath.Join(knobs, "ran"), filepath.Join(knobs, "waiting")
	burst := "clear; touch " + waiting + "; while [ ! -e " + trigger + " ]; do sleep 0.05; done; for i in 1 2 3 4 5 6 7 8; do printf \"G$i \"; sleep 0.1; done; echo GAP-END; touch " + ran + "\r"
	if err := term.SendKeys(burst); err != nil {
		t.Fatalf("type the burst: %v", err)
	}
	waitUntil(t, "the far shell never started to wait for the trigger", uiTimeout, func() (bool, string) {
		_, err := os.Stat(waiting)
		return err == nil, term.Snapshot()
	})
	if err := os.WriteFile(hold, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cut, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the client never cut its connection", uiTimeout, func() (bool, string) {
		log := trpReadLog(clientLog)
		return strings.Contains(log, "lost the connection"), log
	})
	if err := os.WriteFile(trigger, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	const wantBurst = "G1 G2 G3 G4 G5 G6 G7 G8 GAP-END"
	waitUntil(t, "the far pane never ran the burst", uiTimeout, func() (bool, string) {
		_, err := os.Stat(ran)
		return err == nil, trpReadLog(clientLog)
	})
	if strings.Contains(term.Screen().Text(), wantBurst) {
		t.Fatalf("ASSERTION: the output of the burst reached the client while the link was cut, so the cut was not real\n%s", term.Snapshot())
	}
	if err := os.Remove(hold); err != nil {
		t.Fatal(err)
	}
	if err := term.WaitForText(wantBurst, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the output written during the cut never showed in order after the resume: %v\n%s\n%s", err, term.Snapshot(), trpReadLog(clientLog))
	}
	if log := trpReadLog(clientLog); !strings.Contains(log, "resumed the session") {
		t.Fatalf("ASSERTION: the client did not resume its session:\n%s", log)
	}
	if log := trpReadLog(srv.log); !strings.Contains(log, "trp: resumed session") {
		t.Fatalf("ASSERTION: the server did not resume the session:\n%s", log)
	}
	if err := term.SendKeys("echo BACK-$((2+3))\r"); err != nil {
		t.Fatalf("type after the resume: %v", err)
	}
	if err := term.WaitForText("BACK-5", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: input after the resume never reached the far shell: %v\n%s", err, term.Snapshot())
	}
	alive(t, term, "after a cut and a resume over TRP")

	_ = term.Close()
	waitUntil(t, "the server kept the attach of a client that stopped", uiTimeout, func() (bool, string) {
		log := trpReadLog(srv.log)
		return strings.Contains(log, "an attach ended: the client ended the attach"), log
	})
}

// TestTRPRefusals checks what TRP refuses: a server that is not turned on, a
// key that the server does not know, and a server key that does not match the
// pin. Each refusal must say why, and none may reach the far daemon.
func TestTRPRefusals(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	base := t.TempDir()
	remote := remoteMachine(t)
	killDaemon(t, base)
	trpAuthorize(t, remote, trpKey(t, base))
	if out, err := tuiosCLI(t, remote, "new", "work", "--detach"); err != nil {
		t.Fatalf("create the far session: %v: %s", err, out)
	}

	out, err := tuiosCLI(t, remote, "server")
	if err == nil || !strings.Contains(out, "off by default") {
		t.Fatalf("ASSERTION: tuios server with no --listen did not refuse: %v: %s", err, out)
	}
	if out, _ := tuiosCLI(t, remote, "call", "trp-pin"); !strings.Contains(out, `"running":false`) {
		t.Fatalf("ASSERTION: trp-pin says a server runs when none was started: %s", out)
	}
	off := trpServer{port: freePort(t)}
	out, err = trpCLI(t, base, nil, "connect", "--pin", "SHA256:"+strings.Repeat("A", 43), off.uri(""), "--call", "hello")
	if err == nil {
		t.Fatalf("ASSERTION: a connect to a machine with no TRP server did not fail: %s", out)
	}

	srv := startTRPServer(t, remote)

	stranger := t.TempDir()
	trpKey(t, stranger)
	out, err = trpCLI(t, stranger, nil, "connect", "--pin", srv.pin, srv.uri(""), "--call", "list-sessions")
	if err == nil || strings.Contains(out, "work") {
		t.Fatalf("ASSERTION: a key that is not in authorized_keys was let in: %v: %s", err, out)
	}
	waitUntil(t, "the server never logged the refusal of the unknown key", uiTimeout, func() (bool, string) {
		log := trpReadLog(srv.log)
		return strings.Contains(log, "trp: refused"), log
	})

	out, err = trpCLI(t, base, nil, "connect", "--pin", "SHA256:"+strings.Repeat("A", 43), srv.uri(""), "--call", "list-sessions")
	if err == nil || strings.Contains(out, "work") || !strings.Contains(strings.ToLower(out), "pin") {
		t.Fatalf("ASSERTION: a server key that does not match the pin was trusted: %v: %s", err, out)
	}
	out, err = trpCLI(t, base, nil, "connect", srv.uri(""), "--call", "list-sessions")
	if err == nil || !strings.Contains(out, "no pin is kept") {
		t.Fatalf("ASSERTION: a pin that did not match was kept: %v: %s", err, out)
	}
}

// TestTRPKeptPinWinsOverAGivenPin checks that a pin in a tuios:// URI or in
// --pin never replaces the pin kept for the address. tuios connect and
// tuios cp refuse a pin that differs from the kept one before they dial, so
// a link with an attacker's pin cannot send a file or a key proof to
// another server.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "TRP"):
//   - with the trpclient.CheckPin call in runTRPCopy taken out, the test fails
//     at "tuios cp took the pin of the URI over the kept pin".
func TestTRPKeptPinWinsOverAGivenPin(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	base := t.TempDir()
	remote := remoteMachine(t)
	killDaemon(t, base)
	trpAuthorize(t, remote, trpKey(t, base))
	if out, err := tuiosCLI(t, remote, "new", "work", "--detach"); err != nil {
		t.Fatalf("create the far session: %v: %s", err, out)
	}
	srv := startTRPServer(t, remote)
	if out, err := trpCLI(t, base, nil, "connect", "--pin", srv.pin, srv.uri(""), "--call", "list-sessions"); err != nil || !strings.Contains(out, "work") {
		t.Fatalf("the first connect with the right pin failed: %v: %s", err, out)
	}
	other := "SHA256:" + strings.Repeat("B", 42) + "A"
	refusedBeforeDial := func(out string, err error) bool {
		return err != nil && strings.Contains(out, "another key than the one kept") && !strings.Contains(out, "does not match the pin")
	}

	out, err := trpCLI(t, base, nil, "connect", srv.uri("/work?pin="+other), "--call", "list-sessions")
	if !refusedBeforeDial(out, err) {
		t.Fatalf("ASSERTION: tuios connect took the pin of the URI over the kept pin: %v: %s", err, out)
	}
	out, err = trpCLI(t, base, nil, "connect", "--pin", other, srv.uri(""), "--call", "list-sessions")
	if !refusedBeforeDial(out, err) {
		t.Fatalf("ASSERTION: tuios connect took --pin over the kept pin: %v: %s", err, out)
	}
	src := filepath.Join(t.TempDir(), "report.txt")
	if err := os.WriteFile(src, []byte("report\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err = trpCLI(t, base, nil, "cp", src, srv.uri("/report.txt?pin="+other))
	if !refusedBeforeDial(out, err) {
		t.Fatalf("ASSERTION: tuios cp took the pin of the URI over the kept pin: %v: %s", err, out)
	}
	if _, err := os.Stat(filepath.Join(xdgDir(remote, "HOME"), "report.txt")); err == nil {
		t.Fatal("ASSERTION: the file arrived although the pin was refused")
	}

	out, err = trpCLI(t, base, nil, "cp", src, srv.uri("/report.txt?pin="+srv.pin))
	if err != nil {
		t.Fatalf("tuios cp with the kept pin in the URI failed: %v: %s", err, out)
	}
	out, err = trpCLI(t, base, nil, "connect", srv.uri("/work"), "--call", "list-sessions")
	if err != nil || !strings.Contains(out, "work") {
		t.Fatalf("ASSERTION: the kept pin no longer works after the refusals: %v: %s", err, out)
	}
}

// TestTRPBootstrapsThePinOverTheHostLink checks first contact: 'tuios connect
// HOST' asks the far daemon for its pin over the SSH host link, keeps it, and
// then a tuios:// URI connects with no --pin. A pin given by hand that differs
// from the one the host link gives is refused.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "TRP"):
//   - with the check of a pin by hand against the host link's taken out, the
//     test fails at "a pin by hand that differs from the host link's was not
//     refused".
func TestTRPBootstrapsThePinOverTheHostLink(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	base := t.TempDir()
	remote := remoteMachine(t)
	killDaemon(t, base)
	ssh := writeFakeSSHTo(t, base, remote)
	dir := filepath.Join(xdgDir(base, "XDG_CONFIG_HOME"), "tuios")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	conf := "[hosts.build]\naddr = \"someone@127.0.0.1\"\ncommand = \"" + tuiosBin + "\"\nconnect_timeout = 5\n"
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	trpAuthorize(t, remote, trpKey(t, base))
	if out, err := tuiosCLI(t, remote, "new", "work", "--detach"); err != nil {
		t.Fatalf("create the far session: %v: %s", err, out)
	}
	env := []string{"TUIOS_SSH=" + ssh}

	out, err := trpCLI(t, base, env, "connect", "build", "--call", "list-sessions")
	if err == nil || !strings.Contains(out, "no TRP server runs on build") {
		t.Fatalf("ASSERTION: the bootstrap did not say that build runs no TRP server: %v: %s", err, out)
	}

	srv := startTRPServer(t, remote)
	out, err = trpCLI(t, base, env, "connect", "build", "--pin", "SHA256:"+strings.Repeat("A", 43), "--call", "list-sessions")
	if err == nil || !strings.Contains(out, "does not match") {
		t.Fatalf("ASSERTION: a pin by hand that differs from the host link's was not refused: %v: %s", err, out)
	}
	out, err = trpCLI(t, base, env, "connect", "build", "--call", "list-sessions")
	if err != nil || !strings.Contains(out, srv.pin) || !strings.Contains(out, `"name":"work"`) {
		t.Fatalf("ASSERTION: the bootstrap over the host link did not keep the pin and connect: %v: %s", err, out)
	}
	out, err = trpCLI(t, base, nil, "connect", srv.uri(""), "--call", "list-sessions")
	if err != nil || !strings.Contains(out, `"name":"work"`) {
		t.Fatalf("ASSERTION: the pin from the host link was not kept for the tuios:// URI: %v: %s", err, out)
	}
}
