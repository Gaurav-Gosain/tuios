//go:build !windows

package tuie2e

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/testknob"
)

type quietManager struct {
	real string

	mu      sync.Mutex
	answers bool
	asked   []string
}

func startQuietManager(t *testing.T, base, realSocket string) *quietManager {
	t.Helper()
	dir := filepath.Join(xdgDir(base, "XDG_RUNTIME_DIR"), "systemd")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("unix", filepath.Join(dir, "private"))
	if err != nil {
		t.Fatal(err)
	}
	m := &quietManager{real: realSocket}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go m.serve(conn)
		}
	}()
	return m
}

func (m *quietManager) answer() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.answers = true
}

func (m *quietManager) calls() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.asked...)
}

func (m *quietManager) serve(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	m.mu.Lock()
	answers := m.answers
	m.mu.Unlock()
	if !answers {
		_, _ = io.Copy(io.Discard, conn)
		return
	}
	if m.real != "" {
		up, err := net.Dial("unix", m.real)
		if err != nil {
			return
		}
		defer func() { _ = up.Close() }()
		go func() { _, _ = io.Copy(up, conn) }()
		_, _ = io.Copy(conn, up)
		return
	}
	r := bufio.NewReader(conn)
	if _, err := r.ReadString('\n'); err != nil {
		return
	}
	_, _ = io.WriteString(conn, "OK 0123\r\n")
	if _, err := r.ReadString('\n'); err != nil {
		return
	}
	head := make([]byte, 16)
	if _, err := io.ReadFull(r, head); err != nil {
		return
	}
	fields := (int(binary.LittleEndian.Uint32(head[12:])) + 7) / 8 * 8
	rest := make([]byte, fields+int(binary.LittleEndian.Uint32(head[4:])))
	if _, err := io.ReadFull(r, rest); err != nil {
		return
	}
	m.mu.Lock()
	m.asked = append(m.asked, string(rest))
	m.mu.Unlock()
	reply := []byte{'l', 2, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 8, 0, 0, 0, 5, 1, 'u', 0}
	_, _ = conn.Write(append(reply, head[8:12]...))
}

// TestAnAgentStartsWhenTheManagerIsSilent: the user manager takes the
// connection and says nothing, as in a memory shortage. A protocol agent must
// start all the same, sooner than the manager can time out, and its pane says
// so in one line. When the manager answers, tuios asks for the scope of each
// pane and moves the agent and its child. The scope is delegated, because systemd
// moves a process only into such a one.
//
// The stand-in only takes the calls down. "the real one" passes them on to a
// user manager kept for tests, and there the processes must be in the scope.
//
// Negative controls: see NEGATIVE_CONTROLS.md, "A pane's own scope".
func TestAnAgentStartsWhenTheManagerIsSilent(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("systemd scopes are on Linux")
	}
	requireReal(t, "the scope holds the daemon's own pane processes")
	for _, name := range []string{"a stand-in", "the real one"} {
		t.Run(name, func(t *testing.T) {
			realSocket := ""
			if name == "the real one" {
				ownUserManager(t)
				realSocket = filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), "systemd", "private")
			}
			base := t.TempDir()
			killDaemon(t, base)
			manager := startQuietManager(t, base, realSocket)
			t.Setenv(testknob.Env, testknob.Merge(os.Getenv(testknob.Env), "pane_scope=1"))
			t.Setenv("DBUS_SESSION_BUS_ADDRESS", "")
			silentManager(t, base, manager)
		})
	}
}

func silentManager(t *testing.T, base string, manager *quietManager) {
	const sess = "e2e-silent-manager"
	mustCLI(t, base, "new", sess, "--detach")
	type agent struct {
		window string
		pane   int
		pids   []int
	}
	var agents []agent
	for i := range 2 {
		out := filepath.Join(base, fmt.Sprintf("pids-%d", i))
		script := "sh -c 'echo $$ $PPID > " + out + ".tmp; mv " + out + ".tmp " + out + "; sleep 600' & wait"
		began := time.Now()
		window := newCommandWindow(t, base, sess, fmt.Sprintf("agent-%d", i), false, tuiosBin, "agent-proto", "--protocol", "acp", "--", "sh", "-c", script)
		var pids []int
		waitUntil(t, "the agent runs", uiTimeout, func() (bool, string) {
			raw, _ := os.ReadFile(out)
			pids = pids[:0]
			for f := range strings.FieldsSeq(string(raw)) {
				if n, err := strconv.Atoi(f); err == nil {
					pids = append(pids, n)
				}
			}
			return len(pids) == 2, string(raw)
		})
		took := time.Since(began)
		t.Logf("agent %d ran after %v", i, took)
		if took > 3*time.Second {
			t.Errorf("ASSERTION: agent %d started only after %v", i, took)
		}
		const line = "This agent starts without its memory group. tuios tries again later."
		text := waitCapture(t, base, sess, window, line)
		if n := strings.Count(text, line); n != 1 {
			t.Errorf("ASSERTION: the pane says %d times that the agent has no scope yet:\n%s", n, text)
		}
		agents = append(agents, agent{window, panePIDs(t, base, sess)[window], pids})
	}
	if t.Failed() {
		return
	}
	manager.answer()
	for i, a := range agents {
		scope := fmt.Sprintf("-%d.scope", a.pane)
		waitUntil(t, fmt.Sprintf("agent %d is in its scope", i), 45*time.Second, func() (bool, string) {
			if manager.real != "" {
				for _, pid := range append([]int{a.pane}, a.pids...) {
					raw, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cgroup", pid))
					if unit := filepath.Base(strings.TrimSpace(string(raw))); !strings.HasPrefix(unit, "tuios-pane-") || !strings.HasSuffix(unit, scope) {
						return false, fmt.Sprintf("process %d is in %s", pid, raw)
					}
				}
				return true, ""
			}
			calls := manager.calls()
			for _, want := range []struct {
				member, with string
				pid          int
			}{{"StartTransientUnit", "Delegate", a.pane}, {"AttachProcessesToUnit", "", a.pids[0]}, {"AttachProcessesToUnit", "", a.pids[1]}} {
				if !managerAsked(calls, want.member, want.with, scope, want.pid) {
					return false, fmt.Sprintf("no %s of process %d into %s in %d calls", want.member, want.pid, scope, len(calls))
				}
			}
			return true, ""
		})
	}
}

func managerAsked(calls []string, member, with, scope string, pid int) bool {
	id := string(binary.LittleEndian.AppendUint32(nil, uint32(pid)))
	for _, call := range calls {
		if strings.Contains(call, member) && strings.Contains(call, with) && strings.Contains(call, scope) && strings.Contains(call, id) {
			return true
		}
	}
	return false
}

// TestAClosedPaneStartsNoAgent: the pane closes while its agent waits for the
// scope. The hangup ends the wait, and the agent never starts.
func TestAClosedPaneStartsNoAgent(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("systemd scopes are on Linux")
	}
	requireReal(t, "runs the pane program itself")
	mark := filepath.Join(t.TempDir(), "started")
	cmd := exec.Command(tuiosBin, "agent-proto", "--protocol", "acp", "--", "sh", "-c", "echo x > "+mark+"; sleep 5")
	cmd.Env = append(os.Environ(), "TUIOS_PANE_SCOPE=1")
	for _, key := range xdgKeys {
		cmd.Env = append(cmd.Env, key+"="+t.TempDir())
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err := out.Read(make([]byte, 64)); err != nil {
		t.Fatal(err)
	}
	pause(t, "the agent waits for its scope", 100*time.Millisecond)
	if err := cmd.Process.Signal(syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	rest, _ := io.ReadAll(out)
	_ = cmd.Wait()
	if _, err := os.Stat(mark); err == nil {
		t.Errorf("ASSERTION: the agent started after its pane closed:\n%s", rest)
	}
	if strings.Contains(string(rest), "acp:") {
		t.Errorf("ASSERTION: the closed pane still opened a conversation:\n%s", rest)
	}
}
