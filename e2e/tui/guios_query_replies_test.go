package tuie2e

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	guios "github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

const queryRepliesProbe = `#!/usr/bin/env bash
out=$1
until [ -e "$out/go" ]; do sleep 0.05; done
exec python3 -I -c '
import os, re, sys, time, tty, select
out = sys.argv[1]
tty.setraw(0)
os.write(1, b"\x1b[c\x1b[6n")
got = b""
t0 = time.time()
answered = False
while b"KEY" not in got and time.time() - t0 < 20:
    r, _, _ = select.select([0], [], [], 0.1)
    if r:
        got += os.read(0, 4096)
    if not answered and re.search(rb"\x1b\[(?!9;9R|1;2R)\d+;\d+R", got):
        answered = True
        open(out + "/answered", "wb").close()
open(out + "/got", "wb").write(got)
time.sleep(600)
' "$out"
`

var cursorReports = regexp.MustCompile(`\x1b\[[0-9]+;[0-9]+R`)

// TestGuiosSendsNoSecondAnswerToAQuery: a pane asks for the primary device
// attributes (DA1) and the cursor position (CPR). The daemon's emulator
// answers both. The guios client, in a child process with no window, reads
// the pane's stream and writes what the view's terminal writes: its own
// answers to the two queries, then Shift+F3 (a CPR's shape with no query
// waiting) and KEY. The pane must get the daemon's answers once, Shift+F3,
// and KEY. A second DA1 answer is what a program such as Codex leaves in
// the shell's input when it exits after the first.
//
// Negative control: with the reply check taken out of Stream.Write, the
// pane gets two DA1 answers and the client's CPR (9;9R).
func TestGuiosSendsNoSecondAnswerToAQuery(t *testing.T) {
	if v := os.Getenv("TUIOS_E2E_GUIOS_REPLIES_CHILD"); v != "" {
		guiosQueryRepliesChild(v)
		return
	}
	base := t.TempDir()
	const session = "e2e-guios-replies"
	if out, err := tuiosCLI(t, base, "new", session, "--detach"); err != nil {
		t.Fatalf("new: %v\n%s", err, out)
	}
	killDaemon(t, base)
	out := t.TempDir()
	probe := newPaneRunning(t, base, session, "probe", "bash", writeAgentScript(t, base, "probe.sh", queryRepliesProbe), out)

	logPath := filepath.Join(artifactDir(t), "guios-query-replies-client.log")
	logFile, err := os.Create(logPath)
	if err != nil {
		t.Fatalf("create %s: %v", logPath, err)
	}
	defer logFile.Close()
	child := exec.Command(os.Args[0], "-test.run=^TestGuiosSendsNoSecondAnswerToAQuery$", "-test.v")
	child.Dir = workDirIn(t, base)
	child.Env = append(os.Environ(), "TUIOS_E2E_GUIOS_REPLIES_CHILD="+session+" "+probe+" "+out)
	for _, key := range xdgKeys {
		child.Env = append(child.Env, key+"="+xdgDir(base, key))
	}
	child.Stdout, child.Stderr = logFile, logFile
	if err := child.Start(); err != nil {
		t.Fatalf("start the guios client: %v", err)
	}
	t.Cleanup(func() { _ = child.Process.Kill(); _ = child.Wait() })

	got := waitFile(t, filepath.Join(out, "got"), func(s string) bool { return s != "" }, "the probe never wrote what it read")
	b, _ := os.ReadFile(logPath)
	t.Logf("client log:\n%s\nthe pane read: %q", b, got)
	if n := strings.Count(got, "\x1b[?62;"); n != 1 {
		t.Errorf("ASSERTION: the pane read %d DA1 answers, want 1 (the daemon's): %q", n, got)
	}
	if strings.Contains(got, "\x1b[9;9R") {
		t.Errorf("ASSERTION: the client's CPR answer reached the pane after the daemon's: %q", got)
	}
	if n := len(cursorReports.FindAllString(got, -1)); n != 2 {
		t.Errorf("ASSERTION: the pane read %d cursor reports, want 2 (the daemon's CPR and Shift+F3): %q", n, got)
	}
	if !strings.Contains(got, "\x1b[1;2R") || !strings.HasSuffix(got, "KEY") {
		t.Errorf("ASSERTION: the keys the client typed did not reach the pane: %q", got)
	}
}

func guiosQueryRepliesChild(arg string) {
	fail := func(f string, a ...any) {
		fmt.Fprintf(os.Stderr, f+"\n", a...)
		os.Exit(1)
	}
	f := strings.Fields(arg)
	if len(f) != 3 {
		fail("want session, window and folder, got %q", arg)
	}
	name, window, dir := f[0], f[1], f[2]
	c, err := guios.Connect(true)
	if err != nil {
		fail("connect: %v", err)
	}
	if err := c.Call("subscribe", nil, nil); err != nil {
		fail("subscribe: %v", err)
	}
	seen := func() bool {
		var st proto.State
		if c.Call("state", nil, &st) != nil {
			return false
		}
		for _, s := range st.Sessions {
			if s.Name == name {
				return true
			}
		}
		return false
	}
	var s *guios.Stream
	for range 100 {
		if seen() {
			if s, err = guios.AttachVia(guios.Local{}, window); err == nil {
				break
			}
		}
		<-time.After(100 * time.Millisecond)
	}
	if s == nil {
		fail("attach %s: %v", window, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go"), nil, 0o644); err != nil {
		fail("go: %v", err)
	}
	var out []byte
	buf := make([]byte, 4096)
	for !bytes.Contains(out, []byte("\x1b[6n")) {
		n, err := s.Read(buf)
		if err != nil {
			fail("read: %v (read %q)", err, out)
		}
		out = append(out, buf[:n]...)
	}
	fmt.Fprintf(os.Stderr, "the stream showed %q\n", out)
	write := func(ps ...string) {
		for _, p := range ps {
			if _, err := s.Write([]byte(p)); err != nil {
				fail("write %q: %v", p, err)
			}
		}
	}
	write("\x1b[?62;22c", "\x1b[9;9R")
	for deadline := time.Now().Add(20 * time.Second); ; {
		if _, err := os.Stat(filepath.Join(dir, "answered")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			fail("the pane never read the daemon's cursor report")
		}
		<-time.After(20 * time.Millisecond)
	}
	write("\x1b[1;2R", "KEY")
	<-time.After(30 * time.Second)
}
