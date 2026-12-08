package tuie2e

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

type trpNetns struct {
	holder int
}

func newTRPNetns(t *testing.T, relayPort int) trpNetns {
	t.Helper()
	for _, tool := range []string{"unshare", "nsenter", "pasta"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("this test needs %s for a network namespace: %v", tool, err)
		}
	}
	holder := exec.Command("unshare", "--user", "--map-root-user", "--net", "sleep", "3600")
	if err := holder.Start(); err != nil {
		t.Skipf("cannot make a network namespace without root: %v", err)
	}
	done := make(chan struct{})
	go func() { _ = holder.Wait(); close(done) }()
	t.Cleanup(func() {
		_ = holder.Process.Kill()
		<-done
	})
	ns := trpNetns{holder: holder.Process.Pid}
	waitUntil(t, "the network namespace never came up", bootTimeout, func() (bool, string) {
		out, err := ns.command("true").CombinedOutput()
		return err == nil, string(out)
	})
	pidFile := filepath.Join(t.TempDir(), "pasta.pid")
	if out, err := exec.Command("pasta", "--quiet", "-t", "none", "-u", "none", "-U", "none",
		"-T", strconv.Itoa(relayPort), "--pid", pidFile, strconv.Itoa(ns.holder)).CombinedOutput(); err != nil {
		t.Skipf("pasta cannot serve the namespace: %v: %s", err, out)
	}
	t.Cleanup(func() {
		if b, err := os.ReadFile(pidFile); err == nil {
			if pid, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil {
				_ = syscall.Kill(pid, syscall.SIGTERM)
			}
		}
	})
	return ns
}

func (ns trpNetns) command(name string, args ...string) *exec.Cmd {
	full := append([]string{"-t", strconv.Itoa(ns.holder), "-U", "-n", "--preserve-credentials", "--", name}, args...)
	return exec.Command("nsenter", full...)
}

type trpRelay struct {
	url, pin string
	cmd      *exec.Cmd
	done     chan struct{}
	log      string
}

func startTRPRelay(t *testing.T, base string, port int, allow, logPath string) *trpRelay {
	t.Helper()
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatalf("open the relay log: %v", err)
	}
	infoPath := filepath.Join(xdgDir(base, "XDG_STATE_HOME"), "tuios", "trp", "relay.json")
	_ = os.Remove(infoPath)
	cmd := exec.Command(tuiosBin, "relay", "--listen", "127.0.0.1:"+strconv.Itoa(port), "--allow-nodes", allow, "--stats-every", "0")
	cmd.Dir = workDirIn(t, base)
	cmd.Env = trpEnv(base)
	cmd.Stdout, cmd.Stderr = logFile, logFile
	if err := cmd.Start(); err != nil {
		t.Fatalf("start tuios relay: %v", err)
	}
	r := &trpRelay{cmd: cmd, done: make(chan struct{}), log: logPath}
	go func() { _ = cmd.Wait(); _ = logFile.Close(); close(r.done) }()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		<-r.done
	})
	var rec relayRecord
	waitUntil(t, "tuios relay never wrote its record", bootTimeout, func() (bool, string) {
		b, err := os.ReadFile(infoPath)
		if err != nil || json.Unmarshal(b, &rec) != nil || rec.URL == "" {
			return false, trpReadLog(logPath)
		}
		return true, ""
	})
	r.url, r.pin = rec.URL, rec.Pin
	return r
}

// TestTRPReachesANodeThroughARelay runs the server of a far machine in a
// network namespace with no route in, homed on a scratch relay, and
// attaches to it from this machine by its node id through the relay.
//
// What it must do, and how each check could pass wrongly:
//   - The server listens on the loopback of its namespace, so nothing on
//     this machine can reach it directly: a connect to its address and pin
//     from here fails. A test that reached the server directly would pass
//     the checks below without the relay.
//   - The server homes on the relay: the relay log names its node id.
//   - A first connect inside the namespace stands in for a first contact on
//     the same network. Its Welcome gives the relay and a ticket, and the
//     client keeps both. A client that kept no ticket is refused by the
//     relay later.
//   - From this machine, tuios://NODE/work attaches through the relay: the
//     far shell computes the marker, the screen shows the status line that
//     names the relay, and the client log says the connection went through
//     it.
//   - The relay restarts (SIGTERM, then a new process on the same port and
//     key). Both peers get Restarting and connect again, and keys typed after
//     the restart reach the far shell.
//
// The artifacts are trp-reach-attach.txt and trp-reach-attach.png (the
// screen after the attach, with the status line), trp-reach-after.txt (the
// screen after the relay restart), trp-reach.txt (each step), and the logs
// of the relay, the server and the client.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "TRP"):
//   - with Home set to false in Server.home in internal/trpserver/server.go,
//     the test fails at "the server never homed on the relay".
func TestTRPReachesANodeThroughARelay(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	base := t.TempDir()
	remote := remoteMachine(t)
	relayBase := t.TempDir()
	killDaemon(t, base)
	trpAuthorize(t, remote, trpKey(t, base))
	if out, err := tuiosCLI(t, remote, "new", "work", "--detach"); err != nil {
		t.Fatalf("create the far session: %v: %s", err, out)
	}
	art := artifactDir(t)
	var transcript strings.Builder
	step := func(format string, args ...any) {
		transcript.WriteString(strings.TrimRight(fmt.Sprintf(format, args...), "\n") + "\n")
	}
	defer func() { _ = os.WriteFile(filepath.Join(art, "trp-reach.txt"), []byte(transcript.String()), 0o600) }()

	relayPort := freePort(t)
	allow := filepath.Join(t.TempDir(), "relay-nodes")
	if err := os.WriteFile(allow, []byte("# the far server\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	relayLog := filepath.Join(art, "trp-reach-relay.log")
	rl := startTRPRelay(t, relayBase, relayPort, allow, relayLog)
	step("relay %s pin %s", rl.url, rl.pin)

	reachConf := "[trp.reach]\nrelays = [{ url = \"" + rl.url + "\", pin = \"" + rl.pin + "\" }]\n"
	for _, b := range []string{remote, base} {
		dir := filepath.Join(xdgDir(b, "XDG_CONFIG_HOME"), "tuios")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(reachConf), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	ns := newTRPNetns(t, relayPort)
	serverPort := freePort(t)
	serverLog := filepath.Join(art, "trp-reach-server.log")
	logFile, err := os.Create(serverLog)
	if err != nil {
		t.Fatal(err)
	}
	server := ns.command(tuiosBin, "server", "--listen", "127.0.0.1:"+strconv.Itoa(serverPort))
	server.Dir = workDirIn(t, remote)
	server.Env = trpEnv(remote)
	server.Stdout, server.Stderr = logFile, logFile
	if err := server.Start(); err != nil {
		t.Fatalf("start tuios server in the namespace: %v", err)
	}
	serverDone := make(chan struct{})
	go func() { _ = server.Wait(); _ = logFile.Close(); close(serverDone) }()
	t.Cleanup(func() {
		_ = server.Process.Signal(os.Interrupt)
		select {
		case <-serverDone:
		case <-time.After(5 * time.Second):
			_ = server.Process.Kill()
			<-serverDone
		}
	})
	var srv trpServer
	infoPath := filepath.Join(xdgDir(remote, "XDG_STATE_HOME"), "tuios", "trp", "server.json")
	waitUntil(t, "tuios server never wrote its record", bootTimeout, func() (bool, string) {
		b, err := os.ReadFile(infoPath)
		if err != nil || json.Unmarshal(b, &srv) != nil || srv.port == 0 {
			return false, trpReadLog(serverLog)
		}
		return true, ""
	})
	step("server %s pin %s in a namespace on 127.0.0.1:%d", srv.node, srv.pin, srv.port)
	if err := os.WriteFile(allow, []byte("# the far server\n"+srv.node+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the server never homed on the relay", uiTimeout, func() (bool, string) {
		log := trpReadLog(serverLog)
		return strings.Contains(log, "homed on the relay"), log + "\nrelay:\n" + trpReadLog(relayLog)
	})
	step("server homed on the relay")

	direct := srv.uri("")
	if out, err := trpCLI(t, base, nil, "connect", "--pin", srv.pin, direct, "--call", "list-sessions"); err == nil {
		t.Fatalf("ASSERTION: this machine reached the server in the namespace directly, so the test proves nothing about the relay: %s", out)
	}
	_ = os.Remove(filepath.Join(xdgDir(base, "XDG_STATE_HOME"), "tuios", "trp", "known_pins"))
	step("no route in: a direct connect from this machine to %s fails", direct)

	first := ns.command(tuiosBin, "connect", "--pin", srv.pin, direct, "--call", "list-sessions")
	first.Dir = workDirIn(t, base)
	first.Env = trpEnv(base)
	if out, err := first.CombinedOutput(); err != nil || !strings.Contains(string(out), `"name":"work"`) {
		t.Fatalf("ASSERTION: the first contact inside the namespace failed: %v: %s", err, out)
	}
	stateDir := filepath.Join(xdgDir(base, "XDG_STATE_HOME"), "tuios", "trp")
	nodes, _ := os.ReadFile(filepath.Join(stateDir, "known_nodes"))
	tickets, _ := os.ReadFile(filepath.Join(stateDir, "relay_tickets"))
	step("known_nodes after the first contact:\n%s", nodes)
	if !strings.Contains(string(nodes), srv.node+" "+rl.url) {
		t.Fatalf("ASSERTION: known_nodes does not hold the relay of the server:\n%s", nodes)
	}
	if !strings.HasPrefix(string(tickets), "#") || !strings.Contains(string(tickets), srv.node+" ") {
		t.Fatalf("ASSERTION: the client kept no relay ticket of the server:\n%s", tickets)
	}
	step("the client kept a relay ticket of the server")

	byNode := "tuios://" + srv.node + "/"
	out, err := trpCLI(t, base, nil, "connect", byNode, "--call", "list-sessions")
	if err != nil || !strings.Contains(out, `"name":"work"`) {
		t.Fatalf("ASSERTION: list-sessions by node id through the relay: %v: %s\nrelay:\n%s", err, out, trpReadLog(relayLog))
	}
	step("list-sessions by node id through the relay: ok")

	clientLog := filepath.Join(art, "trp-reach-client.log")
	term := startIn(t, base, startOpts{
		args: []string{"connect", "tuios://" + srv.node + "/work", "--log", clientLog},
		env:  []string{"SSH_AUTH_SOCK="},
	})
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return strings.Contains(s.Text(), "╰──")
	}, bootTimeout); err != nil {
		t.Fatalf("ASSERTION: the client never drew the far session: %v\n%s\n%s", err, term.Snapshot(), trpReadLog(clientLog))
	}
	if out, _ := tuiosCLI(t, base, "ls"); strings.Contains(out, "work") {
		t.Fatalf("ASSERTION: this machine's daemon holds the session, so the attach did not go over TRP:\n%s", out)
	}
	relayHost := "127.0.0.1:" + strconv.Itoa(relayPort)
	if err := term.WaitForText("through the relay "+relayHost, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the screen never showed the status line that names the relay: %v\n%s", err, term.Snapshot())
	}
	if err := term.SendKeys("echo RELAY-$((6*7))\r"); err != nil {
		t.Fatalf("type into the far shell: %v", err)
	}
	if err := term.WaitForText("RELAY-42", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: input through the relay never reached the far shell: %v\n%s", err, term.Snapshot())
	}
	saveArtifact(t, term, art, "trp-reach-attach")
	saveScreenPNG(t, term.Screen(), "trp-reach-attach")
	if log := trpReadLog(clientLog); !strings.Contains(log, "through the relay "+relayHost) {
		t.Fatalf("ASSERTION: the client log does not say the connection went through the relay:\n%s", log)
	}
	step("attached by node id through the relay %s, and the far shell answered", relayHost)

	if err := rl.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case <-rl.done:
	case <-time.After(10 * time.Second):
		t.Fatal("ASSERTION: the relay did not stop after SIGTERM")
	}
	step("relay stopped with SIGTERM")
	rl = startTRPRelay(t, relayBase, relayPort, allow, relayLog)
	step("relay started again on the same port")
	waitUntil(t, "the peers never connected to the relay again", uiTimeout, func() (bool, string) {
		slog, clog := trpReadLog(serverLog), trpReadLog(clientLog)
		ok := strings.Contains(slog, "restarts") && strings.Count(slog, "homed on the relay") >= 2 &&
			strings.Contains(clog, "restarts") && strings.Count(clog, "connected to the relay") >= 2
		return ok, "server:\n" + slog + "\nclient:\n" + clog
	})
	step("both peers got Restarting and connected to the relay again")
	if err := term.SendKeys("echo AFTER-$((2+3))\r"); err != nil {
		t.Fatalf("type after the relay restart: %v", err)
	}
	if err := term.WaitForText("AFTER-5", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: input after the relay restart never reached the far shell: %v\n%s\n%s", err, term.Snapshot(), trpReadLog(clientLog))
	}
	saveArtifact(t, term, art, "trp-reach-after")
	step("the far shell answered after the relay restart")
	alive(t, term, "after a relay restart")
}
