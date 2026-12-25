package session

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/atomicfile"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

func TestBrokenReceiptsDoNotBlockSavedMail(t *testing.T) {
	hub, far, _ := startHubAndGatedFar(t)
	makeSessionWithWindow(t, far.daemon, "far")
	waitForHostUp(t, hub, "build")
	store := &far.daemon.agents.deliveries
	if err := os.MkdirAll(filepath.Dir(store.path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	far.daemon.agents.loadDeliveries()
	files, err := filepath.Glob(store.path + ".corrupt-*")
	if err != nil || len(files) != 1 {
		t.Fatalf("broken receipt file was not set aside: %v %v", files, err)
	}
	if data, err := os.ReadFile(files[0]); err != nil || string(data) != "{" {
		t.Fatalf("lost damaged file: %q %v", data, err)
	}
	reply, verr := hub.queueForHost(outboxEntry{Host: "build", Session: "far", Params: []byte(`{"session":"far","text":"sent"}`)}, "offline")
	if verr != nil || reply.(map[string]any)["saved"] != true {
		t.Fatal(reply, verr)
	}
	waitForFarTexts(t, far, "sent")
}

func TestDeliveryRecoversOnFirstRetry(t *testing.T) {
	hub, far, _ := startHubAndGatedFar(t)
	makeSessionWithWindow(t, far.daemon, "far")
	waitForHostUp(t, hub, "build")
	if !far.daemon.log.savedBy(time.Now().Add(5 * time.Second)) {
		t.Fatal("setup")
	}
	far.daemon.log.stopSyncing()
	params := []byte(`{"session":"far","text":"once","delivery_id":"retry"}`)
	if _, err := hub.outbox.call("build", params); err == nil {
		t.Fatal("receiver confirmed an unsynced message")
	}
	far.daemon.log.syncAgain()
	if _, err := hub.outbox.call("build", params); err != nil {
		t.Fatal(err)
	}
	if got := len(farMessages(t, far, "far")); got != 1 {
		t.Fatalf("delivered %d times", got)
	}
}

func TestReceiptsRecoverWithoutRestart(t *testing.T) {
	d, sp := startTestDaemon(t)
	makeSessionWithWindow(t, d, "far")
	path := d.agents.deliveries.path
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	d.agents.loadDeliveries()
	params := map[string]any{"session": "far", "text": "once", "delivery_id": "retry"}
	link := dialLink(t, sp)
	mustRefuse(t, sendJSON(t, link, 1, params), ErrVerbBusy, "receipt read")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("[]"), 0600); err != nil {
		t.Fatal(err)
	}
	result(t, sendJSON(t, link, 2, params))
	if got := len(readAll(t, dialVerb(t, sp), "far")); got != 1 {
		t.Fatalf("delivered %d times", got)
	}
}

func TestDeliveryUsesOneSyncAndCompatFileIsNotTruth(t *testing.T) {
	d, sp := startTestDaemon(t)
	makeSessionWithWindow(t, d, "far")
	if !d.log.savedBy(time.Now().Add(5 * time.Second)) {
		t.Fatal("setup")
	}
	link := dialLink(t, sp)
	var syncs atomic.Int32
	undo := atomicfile.BeforeSync(func() { syncs.Add(1) })
	defer undo()
	params := map[string]any{"session": "far", "text": "one-sync", "delivery_id": "single-sync-1"}
	first := result(t, sendJSON(t, link, 1, params))
	if got := syncs.Load(); got != 1 {
		t.Fatalf("one linked delivery triggered %d fsyncs, want 1", got)
	}
	for i := 2; i <= 4; i++ {
		again := result(t, sendJSON(t, link, i, params))
		if again["message_id"] != first["message_id"] {
			t.Fatalf("send %d returned message_id %v, want %v", i, again["message_id"], first["message_id"])
		}
	}
	if got := len(readAll(t, dialVerb(t, sp), "far")); got != 1 {
		t.Fatalf("4 sends of one ID stored %d copies, want 1", got)
	}
	d.agents.deliveries.file.mu.Lock()
	d.agents.deliveries.file.write = func(string, []byte) error { return errors.New("compat dir broken") }
	d.agents.deliveries.file.mu.Unlock()
	params2 := map[string]any{"session": "far", "text": "still-ok", "delivery_id": "single-sync-2"}
	if res := result(t, sendJSON(t, link, 5, params2)); res["type"] != "agent_message_sent" {
		t.Fatalf("compat write failure blocked delivery: %v", res)
	}
}

func TestDeliveryStepBackToOlderDaemon(t *testing.T) {
	dir := t.TempDir()
	t.Cleanup(useResurrectionDir(dir))
	d1, sp1 := startTestDaemonInDir(t, dir)
	sess := makeSessionWithWindow(t, d1, "far")
	sess.persistNow()
	if !d1.log.savedBy(time.Now().Add(5 * time.Second)) {
		t.Fatal("setup")
	}
	params := map[string]any{"session": "far", "text": "step-back", "delivery_id": "downgrade-1"}
	first := result(t, sendJSON(t, dialLink(t, sp1), 1, params))
	receiptPath := d1.agents.deliveries.path
	logPath := d1.log.path
	d1.Stop()

	receiptData, err := os.ReadFile(receiptPath)
	if err != nil || !strings.Contains(string(receiptData), "downgrade-1") {
		t.Fatalf("received.json missing delivery ID for older daemon: %q %v", receiptData, err)
	}
	logData, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	var stripped bytes.Buffer
	for _, line := range bytes.Split(logData, []byte("\n")) {
		if len(line) == 0 || bytes.Contains(line, []byte(`"op":"delivered"`)) {
			continue
		}
		row := decodeLogRow(line)
		if row == nil {
			continue
		}
		if row.Msg != nil {
			row.Msg.DeliveryID = ""
		}
		stripped.Write(encodeLogRow(nil, row))
	}
	if err := os.WriteFile(logPath, stripped.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	d2, sp2 := startTestDaemonInDir(t, dir)
	defer d2.Stop()
	again := result(t, sendJSON(t, dialLink(t, sp2), 2, params))
	if again["message_id"] != first["message_id"] {
		t.Fatalf("step-back daemon returned message_id %v, want %v", again["message_id"], first["message_id"])
	}
	if got := len(readAll(t, dialVerb(t, sp2), "far")); got != 1 {
		t.Fatalf("step-back retry stored %d copies, want 1", got)
	}
}

func startTestDaemonInDir(t *testing.T, stateDir string) (*Daemon, string) {
	t.Helper()
	t.Setenv("XDG_RUNTIME_DIR", testutil.RuntimeDir(t))
	t.Cleanup(useResurrectionDir(stateDir))
	d := NewDaemon(&DaemonConfig{Version: "test", DisableAutoRestore: false})
	if err := d.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { d.Stop() })
	sp, err := GetSocketPath()
	if err != nil {
		t.Fatalf("GetSocketPath: %v", err)
	}
	return d, sp
}
