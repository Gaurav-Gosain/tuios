//go:build linux

package session

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

func reviewCopies(d *Daemon, text string) int {
	rows, _ := d.log.snapshot(true)
	n := 0
	for _, r := range rows {
		if strings.Contains(string(encodeLogRow(nil, r)), text) {
			n++
		}
	}
	return n
}

// TestReviewARetriedDeliveryIsShownOnce verifies that retrying a delivery ID
// while sync is suspended or failing stores only one message and confirms it
// once syncing works again.
func TestReviewARetriedDeliveryIsShownOnce(t *testing.T) {
	for _, why := range []string{"an upgrade that is undone", "a disk that cannot be written"} {
		t.Run(why, func(t *testing.T) {
			d, sp := startTestDaemon(t)
			makeSessionWithWindow(t, d, "far")
			if !d.log.savedBy(time.Now().Add(5 * time.Second)) {
				t.Fatal("setup")
			}
			undo := func() {}
			if strings.HasPrefix(why, "an upgrade") {
				d.stopSyncing(d.manager.AllSessions(), time.Now().Add(5*time.Second))
				undo = d.syncAgain
			} else {
				dir := filepath.Dir(d.log.path)
				if err := os.Chmod(dir, 0o500); err != nil {
					t.Fatal(err)
				}
				d.log.mu.Lock()
				_ = d.log.f.Close()
				d.log.mu.Unlock()
				undo = func() { _ = os.Chmod(dir, 0o700) }
				t.Cleanup(undo)
			}
			params := map[string]any{"session": "far", "text": "review-once", "delivery_id": "retry-1"}
			for i := range 4 {
				last := sendJSON(t, dialLink(t, sp), i+1, params)
				if last["error"] == nil {
					t.Fatalf("send %d succeeded while sync was blocked", i+1)
				}
				if n := reviewCopies(d, "review-once"); n != 1 {
					t.Fatalf("after send %d: %d copies in the mailbox, want 1", i+1, n)
				}
			}
			undo()
			ok := result(t, sendJSON(t, dialLink(t, sp), 5, params))
			if ok["type"] != "agent_message_sent" {
				t.Fatalf("send after recovery returned %v", ok)
			}
			if n := reviewCopies(d, "review-once"); n != 1 {
				t.Errorf("one message sent with one delivery ID is %d times in the mailbox", n)
			}
			receipt, err := os.ReadFile(d.agents.deliveries.path)
			if err != nil || !strings.Contains(string(receipt), "retry-1") {
				t.Fatalf("receipt missing after recovery: %q %v", receipt, err)
			}
		})
	}
}

// TestReviewAnUpgradeKeepsThePendingDeliveryID verifies that a linked delivery
// arriving during upgrade preparation carries its delivery ID in both the
// handoff state and the message log so the next daemon deduplicates retries.
func TestReviewAnUpgradeKeepsThePendingDeliveryID(t *testing.T) {
	d, sp := startTestDaemon(t)
	makeSessionWithWindow(t, d, "far")
	if !d.log.savedBy(time.Now().Add(5 * time.Second)) {
		t.Fatal("setup")
	}
	link := dialLink(t, sp)
	if err := d.savesReadyForUpgrade(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	first := sendJSON(t, link, 1, map[string]any{"session": "far", "text": "review-upgrade", "delivery_id": "id-upgrade"})
	d.requests.shut(5 * time.Second)
	defer d.requests.open()
	if err := d.savesReadyForUpgrade(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	dr := handoffDaemon{Mail: d.agents.handoffState()}
	d.capturePendingStores(&dr)
	handed, err := json.Marshal(dr)
	if err != nil {
		t.Fatal(err)
	}
	logData, _ := os.ReadFile(d.log.path)
	receipts, _ := os.ReadFile(d.agents.deliveries.path)
	message := strings.Contains(string(handed), "review-upgrade") || strings.Contains(string(logData), "review-upgrade")
	known := strings.Contains(string(handed), "id-upgrade") || strings.Contains(string(receipts), "id-upgrade")
	if message && first["error"] != nil && !known {
		t.Error("the sender was told to retry, and the next daemon does not know the ID: the message is stored twice")
	}

	var restored handoffDaemon
	if err := json.Unmarshal(handed, &restored); err != nil {
		t.Fatal(err)
	}
	d2, sp2 := startTestDaemon(t)
	makeSessionWithWindow(t, d2, "far")
	sid := sidOf(d2, "far")
	box := restored.Mail.Boxes["far"]
	box.SID = sid
	restored.Mail.Boxes["far"] = box
	d2.agents.restore(restored.Mail, map[string]string{"far": sid})
	ok := result(t, sendJSON(t, dialLink(t, sp2), 2, map[string]any{"session": "far", "text": "review-upgrade", "delivery_id": "id-upgrade"}))
	if ok["type"] != "agent_message_sent" {
		t.Fatalf("retry on adopted daemon failed: %v", ok)
	}
	if got := len(readAll(t, dialVerb(t, sp2), "far")); got != 1 {
		t.Fatalf("adopted daemon stored %d copies after retry, want 1", got)
	}
}

// TestDeliveryKill9Helper runs an isolated daemon subprocess for kill -9 tests.
func TestDeliveryKill9Helper(t *testing.T) {
	if os.Getenv("TUIOS_KILL9_HELPER") != "1" {
		return
	}
	stateDir := os.Getenv("TUIOS_KILL9_STATE")
	rtDir := os.Getenv("TUIOS_KILL9_RT")
	mode := os.Getenv("TUIOS_KILL9_MODE")
	t.Setenv("XDG_RUNTIME_DIR", rtDir)
	undo := useResurrectionDir(stateDir)
	defer undo()
	d := NewDaemon(&DaemonConfig{Version: "test", DisableAutoRestore: false})
	if err := d.Start(); err != nil {
		t.Fatalf("helper Start: %v", err)
	}
	if d.manager.GetSession("far") == nil {
		sess := makeSessionWithWindow(t, d, "far")
		sess.persistNow()
	}
	if !d.log.savedBy(time.Now().Add(5 * time.Second)) {
		t.Fatal("helper log did not settle")
	}
	sp, err := GetSocketPath()
	if err != nil {
		t.Fatalf("helper GetSocketPath: %v", err)
	}
	if mode == "evict" {
		sid := sidOf(d, "far")
		for i := range agentMailboxMaxMessages + 16 {
			d.agents.send(sid, AgentMessage{Kind: agentMsgNotice, Session: "far", Text: fmt.Sprintf("fill-%d", i)})
		}
		if !d.log.savedBy(time.Now().Add(10 * time.Second)) {
			t.Fatal("helper evict log did not settle")
		}
	}
	if mode == "nosync" {
		d.log.stopSyncing()
	}
	if err := os.WriteFile(filepath.Join(rtDir, "ready"), []byte(sp), 0o600); err != nil {
		t.Fatal(err)
	}
	select {}
}

func startKill9Helper(t *testing.T, stateDir, mode string) (*exec.Cmd, string) {
	t.Helper()
	rtDir := testutil.RuntimeDir(t)
	readyPath := filepath.Join(rtDir, "ready")
	cmd := exec.Command(os.Args[0], "-test.run=^TestDeliveryKill9Helper$") //tuios:allow-exec test subprocess for kill -9 recovery
	cmd.Env = append(os.Environ(),
		"TUIOS_KILL9_HELPER=1",
		"TUIOS_KILL9_STATE="+stateDir,
		"TUIOS_KILL9_RT="+rtDir,
		"TUIOS_KILL9_MODE="+mode,
	)
	if err := cmd.Start(); err != nil {
		t.Fatalf("start helper: %v", err)
	}
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_, _ = cmd.Process.Wait()
		}
	})
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(readyPath); err == nil && len(data) > 0 {
			return cmd, string(data)
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("kill9 helper did not become ready")
	return nil, ""
}

func kill9Helper(cmd *exec.Cmd) {
	if cmd != nil && cmd.Process != nil {
		_ = syscall.Kill(cmd.Process.Pid, syscall.SIGKILL)
		_, _ = cmd.Process.Wait()
	}
}

func countTextInMessages(t *testing.T, sock, text string) int {
	t.Helper()
	msgs := readAll(t, dialVerb(t, sock), "far")
	n := 0
	for _, m := range msgs {
		if m["text"] == text {
			n++
		}
	}
	return n
}

// TestDeliveryKill9BetweenSteps verifies that SIGKILL between each stage of a
// linked delivery never duplicates a message when the sender retries.
func TestDeliveryKill9BetweenSteps(t *testing.T) {
	stateDir := t.TempDir()

	c1, sp1 := startKill9Helper(t, stateDir, "nosync")
	p1 := map[string]any{"session": "far", "text": "k9-step-1", "delivery_id": "k9-1"}
	resp1 := sendJSON(t, dialLink(t, sp1), 1, p1)
	if resp1["error"] == nil {
		t.Fatalf("expected busy while nosync, got %v", resp1)
	}
	time.Sleep(50 * time.Millisecond)
	kill9Helper(c1)

	c2, sp2 := startKill9Helper(t, stateDir, "normal")
	r1 := result(t, sendJSON(t, dialLink(t, sp2), 2, p1))
	if got := countTextInMessages(t, sp2, "k9-step-1"); got != 1 {
		t.Fatalf("after kill -9 before sync: %d copies, want 1", got)
	}

	p2 := map[string]any{"session": "far", "text": "k9-step-2", "delivery_id": "k9-2"}
	r2 := result(t, sendJSON(t, dialLink(t, sp2), 3, p2))
	_ = os.Remove(filepath.Join(stateDir, "outbox", "received.json"))
	kill9Helper(c2)

	c3, sp3 := startKill9Helper(t, stateDir, "normal")
	r2Again := result(t, sendJSON(t, dialLink(t, sp3), 4, p2))
	if r2Again["message_id"] != r2["message_id"] {
		t.Fatalf("after kill -9 without received.json: message_id %v, want %v", r2Again["message_id"], r2["message_id"])
	}
	if got := countTextInMessages(t, sp3, "k9-step-2"); got != 1 {
		t.Fatalf("after kill -9 without received.json: %d copies, want 1", got)
	}
	if r1Again := result(t, sendJSON(t, dialLink(t, sp3), 5, p1)); r1Again["message_id"] != r1["message_id"] {
		t.Fatalf("earlier ID after kill -9: message_id %v, want %v", r1Again["message_id"], r1["message_id"])
	}

	p3 := map[string]any{"session": "far", "text": "k9-step-3", "delivery_id": "k9-3"}
	r3 := result(t, sendJSON(t, dialLink(t, sp3), 6, p3))
	kill9Helper(c3)

	c4, sp4 := startKill9Helper(t, stateDir, "normal")
	r3Again := result(t, sendJSON(t, dialLink(t, sp4), 7, p3))
	if r3Again["message_id"] != r3["message_id"] {
		t.Fatalf("after kill -9 post-confirm: message_id %v, want %v", r3Again["message_id"], r3["message_id"])
	}
	if got := countTextInMessages(t, sp4, "k9-step-3"); got != 1 {
		t.Fatalf("after kill -9 post-confirm: %d copies, want 1", got)
	}

	p4 := map[string]any{"session": "far", "text": "k9-evicted", "delivery_id": "k9-evict"}
	r4 := result(t, sendJSON(t, dialLink(t, sp4), 8, p4))
	kill9Helper(c4)

	c5, _ := startKill9Helper(t, stateDir, "evict")
	_ = os.Remove(filepath.Join(stateDir, "outbox", "received.json"))
	kill9Helper(c5)

	c6, sp6 := startKill9Helper(t, stateDir, "normal")
	r4Again := result(t, sendJSON(t, dialLink(t, sp6), 9, p4))
	if r4Again["message_id"] != r4["message_id"] {
		t.Fatalf("after ring eviction + kill -9: message_id %v, want %v", r4Again["message_id"], r4["message_id"])
	}
	if got := countTextInMessages(t, sp6, "k9-evicted"); got != 0 {
		t.Fatalf("evicted ID retry added %d new copies to mailbox, want 0", got)
	}
	kill9Helper(c6)
}
