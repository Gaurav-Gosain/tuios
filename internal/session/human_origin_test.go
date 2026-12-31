//go:build linux || darwin

package session

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

const (
	helperSockEnv   = "TUIOS_HELPER_SOCK"
	helperOutEnv    = "TUIOS_HELPER_OUT"
	helperModeEnv   = "TUIOS_HELPER_MODE"
	helperArgsEnv   = "TUIOS_HELPER_ARGS"
	helperDetachEnv = "TUIOS_HELPER_DETACH"
	helperSizeEnv   = "TUIOS_HELPER_SIZE"
	helperShellEnv  = "TUIOS_HELPER_SHELL"
)

// TestHelperSocketCaller is not a test. It is the body of the helper process,
// and skips when it is not one.
func TestHelperSocketCaller(t *testing.T) {
	sock := os.Getenv(helperSockEnv)
	if sock == "" {
		t.Skip("only runs as a helper process")
	}
	out := os.Getenv(helperOutEnv)
	if os.Getenv(helperDetachEnv) != "" {
		deadline := time.Now().Add(5 * time.Second)
		for strconv.Itoa(os.Getppid()) == os.Getenv(helperShellEnv) && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
	}
	var result string
	switch os.Getenv(helperModeEnv) {
	case "attach-host":
		host, sessName, _ := strings.Cut(os.Getenv(helperArgsEnv), " ")
		conn, err := net.DialTimeout("unix", sock, 3*time.Second)
		if err != nil {
			result = "dial: " + err.Error()
			break
		}
		c := NewTUIClient()
		c.conn = conn
		if _, err := openHostConnectionOn(conn, c.reader(), host); err != nil {
			result = "open: " + err.Error()
			break
		}
		if err := c.handshake("test", 80, 24, nil); err != nil {
			result = "handshake: " + err.Error()
			break
		}
		if _, err := c.AttachSession(sessName, false, 80, 24); err != nil {
			result = "attach: " + err.Error()
			break
		}
		result = "nonce:" + c.HumanNonce()
		_ = c.Close()
	case "attach", "attach-served", "attach-force", "attach-probe", "attach-served-probe", "attach-hold", "attach-late-probe":
		mode := os.Getenv(helperModeEnv)
		width, height := 80, 24
		if size := os.Getenv(helperSizeEnv); size != "" {
			_, _ = fmt.Sscanf(size, "%dx%d", &width, &height)
		}
		c := NewTUIClient()
		c.Served = strings.HasPrefix(mode, "attach-served")
		c.AllowNested = mode == "attach-force"
		if strings.HasSuffix(mode, "-probe") {
			c.SetNestProbe(WriteNestProbe(os.Stdout))
		}
		conn, err := net.DialTimeout("unix", sock, 3*time.Second)
		if err != nil {
			result = "dial: " + err.Error()
			break
		}
		c.conn = conn
		if err := c.handshake("test", width, height, nil); err != nil {
			result = "handshake: " + err.Error()
			break
		}
		if _, err := c.AttachSession(os.Getenv(helperArgsEnv), false, width, height); err != nil {
			result = "attach: " + err.Error()
			break
		}
		result = "nonce:" + c.HumanNonce()
		if strings.HasSuffix(mode, "-probe") {
			ended := make(chan string, 1)
			c.OnSessionEnded(func(_, reason string) { ended <- reason })
			c.StartReadLoop()
			if err := os.WriteFile(out+".tmp", []byte(result), 0o600); err == nil {
				_ = os.Rename(out+".tmp", out)
			}
			select {
			case reason := <-ended:
				_ = os.WriteFile(out+".ended", []byte(reason+"|"+c.NestedRefusal()), 0o600)
			case <-time.After(time.Minute):
			}
			return
		}
		if mode == "attach-hold" {
			if err := os.WriteFile(out+".tmp", []byte(result), 0o600); err == nil {
				_ = os.Rename(out+".tmp", out)
			}
			time.Sleep(time.Minute)
		}
		_ = c.Close()
	case "host-verb":
		conn, err := net.DialTimeout("unix", sock, 3*time.Second)
		if err != nil {
			result = "dial: " + err.Error()
			break
		}
		c := NewTUIClient()
		c.conn = conn
		br := c.reader()
		if _, err := openHostConnectionOn(conn, br, "build"); err != nil {
			result = "open: " + err.Error()
			break
		}
		_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
		if _, err := conn.Write([]byte(os.Getenv(helperArgsEnv) + "\n")); err != nil {
			result = "write: " + err.Error()
			break
		}
		line, err := br.ReadString('\n')
		if err != nil {
			result = "read: " + err.Error()
			break
		}
		result = line
		_ = conn.Close()
	case "attach-call":
		name, req, _ := strings.Cut(os.Getenv(helperArgsEnv), "\n")
		conn, err := net.DialTimeout("unix", sock, 3*time.Second)
		if err != nil {
			result = "dial: " + err.Error()
			break
		}
		c := NewTUIClient()
		c.conn = conn
		if err := c.handshake("test", 80, 24, nil); err != nil {
			result = "handshake: " + err.Error()
			break
		}
		if _, err := c.AttachSession(name, false, 80, 24); err != nil {
			result = "attach: " + err.Error()
			break
		}
		result = helperSend(sock, strings.ReplaceAll(req, "NONCE", c.HumanNonce()))
		_ = c.Close()
	case "hold":
		holdConnections(sock, out, os.Getenv(helperArgsEnv))
		return
	default:
		var got []string
		for req := range strings.SplitSeq(os.Getenv(helperArgsEnv), "\n") {
			got = append(got, strings.TrimSpace(helperSend(sock, req)))
		}
		result = strings.Join(got, "\n")
	}
	if err := os.WriteFile(out+".tmp", []byte(result), 0o600); err == nil {
		_ = os.Rename(out+".tmp", out)
	}
}

func helperSend(sock, req string) string {
	conn, err := net.DialTimeout("unix", sock, 3*time.Second)
	if err != nil {
		return "dial: " + err.Error()
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Write([]byte(req + "\n")); err != nil {
		return "write: " + err.Error()
	}
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		return "read: " + err.Error()
	}
	return line
}

func helperCommand(t *testing.T, sock, out, mode, args string) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	q := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
	return helperShellEnv + "=$$ " + helperSockEnv + "=" + q(sock) + " " + helperOutEnv + "=" + q(out) + " " +
		helperModeEnv + "=" + q(mode) + " " + helperArgsEnv + "=" + q(args) + " " +
		q(exe) + " -test.run='^TestHelperSocketCaller$'"
}

func waitHelper(t *testing.T, out string) string {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(out); err == nil {
			return string(b)
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("the helper process wrote nothing")
	return ""
}

func detachedCall(t *testing.T, sock, mode, args string, extra ...string) map[string]any {
	t.Helper()
	return detachedCalls(t, sock, mode, args, extra...)[0]
}

func detachedCalls(t *testing.T, sock, mode, args string, extra ...string) []map[string]any {
	t.Helper()
	out := filepath.Join(t.TempDir(), "out")
	cmd := exec.Command("/bin/sh", "-c", helperCommand(t, sock, out, mode, args)+" &")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "TUIOS_PANE_ID=") && !strings.HasPrefix(kv, "TUIOS_WINDOW_ID=") && !strings.HasPrefix(kv, "TUIOS_SOCKET=") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(append(cmd.Env, extra...), helperDetachEnv+"=1")
	if err := cmd.Run(); err != nil {
		t.Fatalf("sh: %v", err)
	}
	raw := waitHelper(t, out)
	var all []map[string]any
	for line := range strings.SplitSeq(strings.TrimSpace(raw), "\n") {
		var resp map[string]any
		if err := json.Unmarshal([]byte(line), &resp); err != nil {
			t.Fatalf("helper said %q", raw)
		}
		all = append(all, resp)
	}
	return all
}

// TestPeerPIDIsTheCaller checks the kernel's record: a connection made from
// this process reports this process.
func TestPeerPIDIsTheCaller(t *testing.T) {
	skipWithoutPeerPID(t)
	d, sp := startTestDaemon(t)
	c := dialVerb(t, sp)
	c.call(t, `{"id":1,"verb":"hello","params":{"protocol":1}}`)
	d.clientsMu.RLock()
	defer d.clientsMu.RUnlock()
	found := false
	for _, cs := range d.clients {
		if cs.peerPID == os.Getpid() {
			found = true
		}
	}
	if !found {
		t.Errorf("no connection reports pid %d, the process that dialed", os.Getpid())
	}
}

// TestAPaneAttachIsIssuedNoNonce covers the route around the refusal: an agent
// that attaches from its pane to get the nonce the person's replies carry. The
// attach is to another session, because an attach to the pane's own session is
// refused outright (nested_attach.go).
func TestAPaneAttachIsIssuedNoNonce(t *testing.T) {
	skipWithoutPeerPID(t)
	d, sp := startTestDaemon(t)
	sess, _, b := twoWindowSession(t, d, "nonce")
	makeSessionWithWindow(t, d, "nonce-other")
	out := filepath.Join(t.TempDir(), "out")
	runInPane(t, d, sess, b, helperCommand(t, sp, out, "attach", "nonce-other"))
	if got := waitHelper(t, out); got != "nonce:" {
		t.Errorf("an attach from a pane got %q, want no nonce", got)
	}
}

// TestADetachedProcessWithAPaneEnvironmentCannotSendAsHuman covers an orphan
// that also left the pane's terminal. What still says where it came from is
// the environment the pane gave it, and a process without it is served as any
// caller outside a pane is.
func TestADetachedProcessWithAPaneEnvironmentCannotSendAsHuman(t *testing.T) {
	skipWithoutPeerPID(t)
	d, sp := startTestDaemon(t)
	_, a, b := twoWindowSession(t, d, "env")
	req := `{"id":1,"verb":"send-agent-message","params":{"session":"env","to":"` + a + `","from":"human","text":"yes"}}`

	run := func(envName, paneID string) map[string]any {
		t.Helper()
		if paneID == "" {
			return detachedCall(t, sp, "send", req)
		}
		return detachedCall(t, sp, "send", req, envName+"="+paneID)
	}

	for name, value := range map[string]string{"TUIOS_PANE_ID": b, "TUIOS_WINDOW_ID": b, "TUIOS_SOCKET": sp} {
		resp := run(name, value)
		if e, _ := resp["error"].(map[string]any); e == nil || e["code"] != ErrVerbForbidden {
			t.Errorf("a detached process with %s=%s was not refused: %v", name, value, resp)
		}
	}
	if resp := run("TUIOS_PANE_ID", "not-a-window-here"); resp["error"] != nil {
		t.Errorf("a pane id this daemon does not hold was refused: %v", resp)
	}
	res := result(t, run("", ""))
	if res["claimed_human"] != true {
		t.Errorf("a process outside every pane was not stored as a claim: %v", res)
	}
}

// TestAPaneReadOfThePersonsInboxIsAPeek covers the quiet version of acting as
// the person: reading their mail marks it read, which clears the unread count
// on their rail. From a pane that read is served as a peek.
func TestAPaneReadOfThePersonsInboxIsAPeek(t *testing.T) {
	skipWithoutPeerPID(t)
	d, sp := startTestDaemon(t)
	sess, a, b := twoWindowSession(t, d, "peekh")
	c := dialVerb(t, sp)
	c.call(t, `{"id":1,"verb":"send-agent-message","params":{"session":"peekh","to":"human","from":"`+a+`","text":"please look"}}`)

	out := filepath.Join(t.TempDir(), "out")
	req := `{"id":1,"verb":"read-agent-messages","params":{"session":"peekh","to":"human"}}`
	runInPane(t, d, sess, b, helperCommand(t, sp, out, "send", req))
	var resp map[string]any
	if err := json.Unmarshal([]byte(waitHelper(t, out)), &resp); err != nil {
		t.Fatal(err)
	}
	if res := result(t, resp); res["peek_forced"] != true {
		t.Errorf("a pane's read of the person's inbox was not a peek: %v", res)
	}
	unread := result(t, c.call(t, `{"id":2,"verb":"read-agent-messages","params":{"session":"peekh","to":"human","unread":true,"peek":true}}`))
	if n, _ := unread["messages"].([]any); len(n) != 1 {
		t.Errorf("a pane's read marked the person's mail read: %v", unread)
	}
}

// TestAPaneCannotAskAsHuman: an ask records who asked, and an ask from human
// reads as the person asking.
func TestAPaneCannotAskAsHuman(t *testing.T) {
	skipWithoutPeerPID(t)
	d, sp := startTestDaemon(t)
	sess, a, b := twoWindowSession(t, d, "askh")
	out := filepath.Join(t.TempDir(), "out")
	req := `{"id":1,"verb":"ask-agent","params":{"session":"askh","window":"` + a + `","from":"human","text":"echo hi"}}`
	runInPane(t, d, sess, b, helperCommand(t, sp, out, "send", req))
	var resp map[string]any
	if err := json.Unmarshal([]byte(waitHelper(t, out)), &resp); err != nil {
		t.Fatal(err)
	}
	if code := errCode(t, resp); code != ErrVerbForbidden {
		t.Errorf("ask-agent from human from a pane: code %q, want %q", code, ErrVerbForbidden)
	}
}

// TestAPaneCannotDismissAttentionWithACopiedNonce holds dismiss-attention to
// the same check as a reply from human. The Inbox is the person's list of what
// waits for them, so emptying it is acting as the person. A pane that got hold
// of the live nonce of the person's client is still refused, and the item
// stays open.
func TestAPaneCannotDismissAttentionWithACopiedNonce(t *testing.T) {
	skipWithoutPeerPID(t)
	d, sp := startTestDaemon(t)
	sess, a, b := twoWindowSession(t, d, "dismissh")
	c := dialVerb(t, sp)
	setAgentState(t, c, "dismissh", a, "needs_input", "approval", "approve Bash: rm -rf build")
	items := waitAttention(t, c, "an approval", hasKind(AttentionApproval, a))
	id := items[0]["id"].(string)

	tui := attachTUI(t, sp, "dismissh")
	out := filepath.Join(t.TempDir(), "out")
	req := `{"id":1,"verb":"dismiss-attention","params":{"id":"` + id + `","human_nonce":"` + tui.HumanNonce() + `"}}`
	runInPane(t, d, sess, b, helperCommand(t, sp, out, "send", req))
	var resp map[string]any
	if err := json.Unmarshal([]byte(waitHelper(t, out)), &resp); err != nil {
		t.Fatal(err)
	}
	if code := errCode(t, resp); code != ErrVerbNotHuman {
		t.Fatalf("dismiss-attention from a pane with the person's nonce: code %q, want %q", code, ErrVerbNotHuman)
	}
	if items, _ := listAttention(t, c, ""); !hasKind(AttentionApproval, a)(items) {
		t.Errorf("a refused dismiss closed the item: %v", items)
	}
}

// TestPaneOriginOfThisProcess: the daemon's own process, which is where an
// in-process client runs, is not inside a pane, and a pane's shell is.
func TestPaneOriginOfThisProcess(t *testing.T) {
	skipWithoutPeerPID(t)
	d, _ := startTestDaemon(t)
	sess := makeSessionWithWindow(t, d, "origin")
	if from, why := d.paneOrigin(os.Getpid()); from {
		t.Errorf("the daemon's own process counts as a pane: %s", why)
	}
	pty := sess.GetPTY(sess.GetState().Windows[0].PTYID)
	if pty == nil || pty.ShellPID() <= 0 {
		t.Fatal("the window has no shell")
	}
	if from, _ := d.paneOrigin(pty.ShellPID()); !from {
		t.Error("a pane's shell does not count as inside a pane")
	}
	if from, why := d.paneOrigin(1 << 30); !from || why != paneOriginUnreadable {
		t.Errorf("an unreadable pid: from %v (%s), want inside a pane, unreadable", from, why)
	}
}

func startHubAndLinkedFar(t *testing.T) (*Daemon, *farSide) {
	t.Helper()
	t.Setenv("XDG_RUNTIME_DIR", testutil.RuntimeDir(t))
	t.Cleanup(useResurrectionDir(t.TempDir()))
	dir, err := os.MkdirTemp("", "far")
	if err != nil {
		t.Fatalf("temp dir: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	far := &farSide{socket: filepath.Join(dir, "s")}
	far.daemon = NewDaemon(&DaemonConfig{Version: "far-build", SocketPath: far.socket, DisableAutoRestore: true})
	if err := far.daemon.Start(); err != nil {
		t.Fatalf("start the far daemon: %v", err)
	}
	t.Cleanup(far.daemon.Stop)

	dial := func(_ context.Context, _ federation.Host) (federation.Transport, error) {
		hubR, remoteW, err := os.Pipe()
		if err != nil {
			return nil, err
		}
		remoteR, hubW, err := os.Pipe()
		if err != nil {
			return nil, err
		}
		hub := &pipeTransport{r: hubR, w: hubW}
		remote := &pipeTransport{r: remoteR, w: remoteW}
		far.mu.Lock()
		far.links = append(far.links, hub, remote)
		far.dials++
		far.mu.Unlock()
		go func() {
			_ = federation.ServeProxyFor(remote, remote, func(open federation.StreamOpen) (net.Conn, error) {
				path := LinkSocketPath(far.socket)
				if open.Human {
					path = LinkHumanSocketPath(far.socket)
				}
				return net.DialTimeout("unix", path, 3*time.Second)
			})
			_ = remote.Close()
		}()
		return hub, nil
	}
	hub := NewDaemon(&DaemonConfig{
		Version:            "hub",
		DisableAutoRestore: true,
		Hosts:              []federation.Host{{Name: "build", Addr: "unused"}},
		HostDial:           dial,
	})
	if err := hub.Start(); err != nil {
		t.Fatalf("start the hub daemon: %v", err)
	}
	t.Cleanup(hub.Stop)
	return hub, far
}

// TestAHubVouchesOnlyForACallerOutsideItsPanes covers the link half of acting
// as the person. The far daemon cannot see who on the hub asked for a
// connection, so the hub says it in the stream's open frame. The person's
// client, outside every pane, attaches with a nonce and its reply verifies. An
// agent in one of the hub's panes that attaches to the same far session gets
// no nonce, so it cannot verify a reply there either.
func TestAHubVouchesOnlyForACallerOutsideItsPanes(t *testing.T) {
	skipWithoutPeerPID(t)
	hub, far := startHubAndLinkedFar(t)
	_, a, _ := twoWindowSession(t, far.daemon, "far")
	hubSess, _, hubPane := twoWindowSession(t, hub, "local")
	waitForHostUp(t, hub, "build")

	person, _ := connectThrough(t, "build", "far")
	nonce := person.HumanNonce()
	if nonce == "" {
		t.Fatal("the person's attach through the hub was issued no nonce")
	}
	vc, _, err := DialVerbClientThroughHost("build", "test")
	if err != nil {
		t.Fatalf("dial through host: %v", err)
	}
	t.Cleanup(func() { _ = vc.Close() })
	raw, err := vc.Call("send-agent-message", map[string]any{"session": "far", "to": a, "from": AgentInboxHuman, "text": "yes", "human_nonce": nonce})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	var sent map[string]any
	_ = json.Unmarshal(raw, &sent)
	if sent["verified_human"] != true {
		t.Errorf("the person's reply over the link was not verified: %v", sent)
	}

	hubSock, err := GetSocketPath()
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "out")
	runInPane(t, hub, hubSess, hubPane, helperCommand(t, hubSock, out, "attach-host", "build far"))
	if got := waitHelper(t, out); got != "nonce:" {
		t.Errorf("an attach from a hub pane through the link got %q, want no nonce", got)
	}
}
