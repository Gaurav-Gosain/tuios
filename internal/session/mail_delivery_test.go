package session

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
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
	reply, verr := hub.queueForHost("build", "far", "", []byte(`{"session":"far","text":"sent"}`), "offline")
	if verr != nil || reply.(map[string]any)["saved"] != true {
		t.Fatal(reply, verr)
	}
	waitForFarTexts(t, far, "sent")
}

func TestDeliveryRecoversOnFirstRetry(t *testing.T) {
	hub, far, _ := startHubAndGatedFar(t)
	makeSessionWithWindow(t, far.daemon, "far")
	waitForHostUp(t, hub, "build")
	file := &far.daemon.agents.deliveries.file
	file.mu.Lock()
	file.write = func(string, []byte) error { return errors.New("disk full") }
	file.mu.Unlock()
	params := []byte(`{"session":"far","text":"once","delivery_id":"retry"}`)
	if _, err := hub.outbox.call("build", params); err == nil {
		t.Fatal("receiver confirmed an unsaved receipt")
	}
	file.wait()
	file.mu.Lock()
	file.write = nil
	file.mu.Unlock()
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
