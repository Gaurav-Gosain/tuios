package tuie2e

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func (s *stallStage) takenCount(text string) int {
	s.t.Helper()
	raw, err := os.ReadFile(s.mode + ".taken")
	if err != nil && !os.IsNotExist(err) {
		s.t.Fatal(err)
	}
	return strings.Count(string(raw), text)
}

func (s *stallStage) queuedRows() []map[string]any {
	s.t.Helper()
	res := mustCall(s.t, s.base, "list-queued", map[string]any{"session": s.sess, "window": s.win})
	var rows []map[string]any
	list, _ := res["entries"].([]any)
	for _, e := range list {
		row, _ := e.(map[string]any)
		rows = append(rows, map[string]any{"id": row["id"], "at": row["at"], "by": row["by"], "preview": row["preview"], "state": row["state"]})
	}
	return rows
}

func (s *stallStage) upgrade(binary string) {
	s.t.Helper()
	img := helloImage(s.t, s.base)
	_ = mustCall(s.t, s.base, "test-handoff", map[string]any{"binary": binary})
	awaitNewImage(s.t, s.base, img, 30*time.Second)
}

func (s *stallStage) waitTaken(text, step string) {
	s.t.Helper()
	waitUntil(s.t, step, uiTimeout, func() (bool, string) {
		return s.takenCount(text) > 0, fmt.Sprintf("queue: %s\nscreen:\n%s", s.queueState(), s.screen())
	})
}

// TestDaemonUpgradeKeepsQueuedMessages queues messages for a working agent and
// upgrades the daemon. The new image must list the same messages, in order,
// and type each of them once as the agent comes to rest. A new message must
// get an id that no carried message has. Then it upgrades the daemon at five
// moments around the typing of a message, and the agent must get each message
// one time.
func TestDaemonUpgradeKeepsQueuedMessages(t *testing.T) {
	upgradeKeepsQueuedMessages(t)
}

// TestDaemonUpgradeKeepsQueuedMessagesOnASlowDisk is the same on a disk that
// takes 1.5 seconds for each fsync, so a save takes 3 seconds.
func TestDaemonUpgradeKeepsQueuedMessagesOnASlowDisk(t *testing.T) {
	upgradeKeepsQueuedMessages(t, knob("fsync_ms=1500"))
}

func upgradeKeepsQueuedMessages(t *testing.T, env ...string) {
	t.Helper()
	requireReal(t, "live upgrade execs a new binary")
	base := t.TempDir()
	startHandoffDaemon(t, base, env...)
	second := copyTuios(t)
	s := newStallStageAt(t, base, "queue-upgrade")
	s.hook("UserPromptSubmit", "working")

	names := []string{"carried-one-51aa", "carried-two-9c3e"}
	for _, n := range names {
		s.cli("queue "+n, "queue", "-s", s.sess, "-w", s.win, n)
	}
	before := s.queuedRows()
	if len(before) != 2 {
		t.Fatalf("queued %v, want two messages", before)
	}
	s.upgrade(second)
	after := s.queuedRows()
	if fmt.Sprint(after) != fmt.Sprint(before) {
		t.Fatalf("ASSERTION: the new daemon lists %v, and the old one answered ok for %v", after, before)
	}
	for _, row := range before {
		out, _ := tuiosCLI(t, base, "read-agent", "-s", s.sess, "-w", s.win, "--answer-to", fmt.Sprint(row["id"]))
		if !strings.Contains(out, "it waits in the queue") {
			t.Errorf("ASSERTION: after the upgrade the ID %v gives:\n%s", row["id"], out)
		}
	}
	if st := readAgentState(t, base, s.sess, s.win); st.State != "working" {
		t.Fatalf("the agent is %s after the upgrade, want working", st.State)
	}
	s.cli("queue a third", "queue", "-s", s.sess, "-w", s.win, "carried-three-77d0")
	rows := s.queuedRows()
	if len(rows) != 3 || rows[2]["id"] == rows[0]["id"] || rows[2]["id"] == rows[1]["id"] {
		t.Fatalf("ASSERTION: the message queued after the upgrade shares an id: %v", rows)
	}
	for _, n := range append(names, "carried-three-77d0") {
		s.rest()
		s.waitTaken(n, "the agent takes "+n)
		s.hook("UserPromptSubmit", "working")
	}

	for i := range 5 {
		s.rest()
		name := fmt.Sprintf("raced-%d-e4b1", i)
		s.cli("queue "+name, "queue", "-s", s.sess, "-w", s.win, name)
		pause(t, "the upgrade starts at another moment of the typing each time", time.Duration(800+i*120)*time.Millisecond)
		s.upgrade(second)
		s.waitTaken(name, "the agent takes "+name)
		s.hook("UserPromptSubmit", "working")
		waitUntil(t, "the queue is empty", uiTimeout, func() (bool, string) {
			return len(s.queuedRows()) == 0, s.queueState()
		})
	}
	s.rest()
	for i := range 5 {
		name := fmt.Sprintf("raced-%d-e4b1", i)
		if n := s.takenCount(name); n != 1 {
			t.Errorf("ASSERTION: the agent took %s %d times, want once", name, n)
		}
	}
	writeHandoffArtifact(t, map[string]any{"before": before, "after": after, "stats": handoffStats(t, base)})
}

// TestDaemonUpgradeKeepsAStalledMessage upgrades the daemon while a message
// that the agent did not take is still in its input box. The new image must
// list it as stalled, must not type it again, and must drop it when the agent
// takes it.
func TestDaemonUpgradeKeepsAStalledMessage(t *testing.T) {
	requireReal(t, "live upgrade execs a new binary")
	base := t.TempDir()
	startHandoffDaemon(t, base)
	second := copyTuios(t)
	s := newStallStageAt(t, base, "queue-upgrade-stalled")
	s.hook("UserPromptSubmit", "working")
	s.hook("Stop", "done")
	s.setMode("busy")
	const marker = "stalled-over-upgrade-2f6d"
	s.queue(marker)
	s.waitQuestion("Enter not read as submit", true, 3*promptStallE2E)

	s.upgrade(second)
	if out := s.queueState(); !strings.Contains(out, "stalled") {
		t.Fatalf("ASSERTION: the new daemon does not list the stalled message: %q", out)
	}
	s.waitQuestion("after the upgrade", true, uiTimeout)
	s.setMode("take")
	s.cli("the person presses Enter", "send-keys", "-s", s.sess, "-w", s.win, "Enter")
	s.waitTaken(marker, "the agent takes the message")
	s.waitQuestion("taken after the upgrade", false, uiTimeout)
	if out := s.queueState(); !strings.Contains(out, "Nothing is queued") {
		t.Errorf("ASSERTION: the message stayed queued after the agent took it: %q", out)
	}
	if n := s.takenCount(marker); n != 1 {
		t.Errorf("ASSERTION: the agent took the message %d times, want once", n)
	}
}
