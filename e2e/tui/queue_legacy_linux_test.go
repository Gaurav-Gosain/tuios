package tuie2e

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestQueueRetainedCodex(t *testing.T) {
	old := os.Getenv("TUIOS_E2E_OLD_BIN")
	if old == "" {
		t.Skip("set TUIOS_E2E_OLD_BIN to the older adapter binary")
	}
	requireReal(t, "the private daemon must execute the replacement binary")
	base := t.TempDir()
	t.Setenv("PATH", base+string(os.PathListSeparator)+os.Getenv("PATH"))
	script := strings.Replace(crashingCodex, "while IFS=", `name=$(cat "$here/pane")
echo "$PPID $$" > "$here/$name"
while IFS=`, 1)
	script = strings.Replace(script, `*'"method":"turn/start"'*)`, `*'"method":"turn/start"'*)
    echo "$name $PPID $$ $line" >> "$here/requests"`, 1)
	script = strings.Replace(script, `echo '{"method":"turn/completed"`, `echo '{"method":"item/completed","params":{"threadId":"th-77","turnId":"tu-1","item":{"type":"agentMessage","id":"final","text":"received once"}}}'
        echo '{"method":"turn/completed"`, 1)
	writeScript(t, base, "codex", strings.TrimPrefix(script, "#!/bin/sh\n"))
	killDaemon(t, base)
	if out, err := tuiosCLIBinEnv(t, old, base, nil, "start-server"); err != nil {
		t.Fatalf("start: %v %s", err, out)
	}
	const sess = "crew"
	newCommandWindow(t, base, sess, "lead", false, "sleep", "600")
	read := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(base, name))
		return strings.TrimSpace(string(b))
	}
	panes := []string{"legacy", "control"}
	for _, name := range panes {
		if err := os.WriteFile(filepath.Join(base, "pane"), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
		mustCLI(t, base, "start-agent", "codex", "--protocol", "codex", "-s", sess, "--name", name, "--cwd", base)
		waitCapture(t, base, sess, name, "connected to codex")
		waitCapture(t, base, sess, name, "type a prompt")
	}
	expected, err := os.Stat(old)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := func(label string) {
		t.Helper()
		for _, name := range panes {
			var pid, server int
			if _, err := fmt.Sscan(read(name), &pid, &server); err != nil {
				t.Fatal(err)
			}
			image, err := os.Stat(fmt.Sprintf("/proc/%d/exe", pid))
			if err != nil || !os.SameFile(expected, image) {
				t.Fatalf("unexpected adapter %s pid=%d %v", name, pid, err)
			}
			frame := strings.TrimSpace(capture(t, base, sess, name))
			t.Logf("%s pane=%s adapter=%s pid=%d receiver=%d frame=%q", label, name, old, pid, server, frame)
			if !strings.HasSuffix(frame, "> type a prompt") {
				t.Fatalf("editor not empty: %q", frame)
			}
		}
	}
	snapshot("before")
	for _, name := range panes {
		if read(name) == "" {
			t.Fatal("missing receiver", name)
		}
	}
	pids := panePIDs(t, base, sess)
	before := helloImage(t, base)
	if _, out, err := daemonUpgrade(t, base, tuiosBin); err != nil {
		t.Fatalf("upgrade: %v %s", err, out)
	}
	after := awaitNewImage(t, base, before, 20*time.Second)
	newExe, execErr := os.Stat(fmt.Sprintf("/proc/%d/exe", after.PID))
	want, statErr := os.Stat(tuiosBin)
	if execErr != nil || statErr != nil || !os.SameFile(newExe, want) {
		t.Fatal("wrong daemon binary")
	}
	if before.PID != after.PID || !maps.Equal(pids, panePIDs(t, base, sess)) {
		t.Fatal("replaced pane or daemon")
	}
	t.Logf("daemon pid=%d replacement=%s panes=%v", after.PID, tuiosBin, pids)
	snapshot("after update")
	const body = "after-update-only"
	id := mustCall(t, base, "queue-prompt", map[string]string{"session": sess, "window": "legacy", "text": body})["id"].(string)
	t.Logf("queued id=%s body=%s", id, body)
	rows := func() string { return mustCLI(t, base, "queue", "ls", "-s", sess, "--json") }
	defer func() { t.Logf("queue=%s requests=%s", rows(), read("requests")) }()
	waitTextOf(t, "one retained start", 12*time.Second, func() string { return read("requests") }, func(s string) bool { return strings.Contains(s, body) })
	waitTextOf(t, "queue drained", uiTimeout, rows, func(s string) bool { return !strings.Contains(s, id) })
	waitCapture(t, base, sess, "legacy", "type a prompt")
	time.Sleep(1500 * time.Millisecond)
	snapshot("after prompt")
	got := read("requests")
	if !strings.HasPrefix(got, "legacy "+read("legacy")+" ") || strings.Count(got, body) != 1 || strings.Contains(got, "\n") {
		t.Fatal("wrong recipient or duplicate", got)
	}
	for _, bin := range []string{old, tuiosBin} {
		out, err := tuiosCLIBinEnv(t, bin, base, nil, "read-agent", "-s", sess, "-w", "legacy", "--answer-to", id, "--json")
		t.Logf("reader=%s reply=%s", bin, out)
		var response toldAgent
		if err != nil || json.Unmarshal([]byte(out), &response) != nil || response.Prompt.ID != id || !response.Prompt.Taken || len(response.Turns) != 1 || response.Turns[0].Question != body || !strings.Contains(out, "received once") {
			t.Fatal("prompt not found", err)
		}
	}
	mustCLI(t, base, "send-text", "-s", sess, "-w", "legacy", "personal draft")
	waitCapture(t, base, sess, "legacy", "> personal draft")
	held := mustCall(t, base, "queue-prompt", map[string]string{"session": sess, "window": "legacy", "text": "keep-behind-draft"})["id"].(string)
	time.Sleep(5500 * time.Millisecond)
	frame := strings.TrimSpace(capture(t, base, sess, "legacy"))
	t.Logf("draft held id=%s frame=%q queue=%s", held, frame, rows())
	if !strings.HasSuffix(frame, "> personal draft") || read("requests") != got || !strings.Contains(rows(), held) {
		t.Fatal("draft overwritten or queued follower submitted")
	}
	mustCall(t, base, "cancel-queued", map[string]string{"session": sess, "id": held})
}
