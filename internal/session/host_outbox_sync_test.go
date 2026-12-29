package session

import (
	"os"
	"path/filepath"
	"testing"
)

func TestQueuedMailRequiresSavedAttachments(t *testing.T) {
	d, _ := startTestDaemon(t)
	src := filepath.Join(t.TempDir(), "report.txt")
	if err := os.WriteFile(src, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	copies, verr := d.copyAttachments(nil, []string{src})
	if verr != nil {
		t.Fatal(verr)
	}
	if err := os.Remove(copies[0]); err != nil {
		t.Fatal(err)
	}
	reply, verr := d.queueForHost(outboxEntry{Host: "build", Session: "far", Params: []byte(`{"attachments":["report.txt"]}`), Copies: copies}, "offline")
	if verr != nil {
		t.Fatal(verr)
	}
	res := reply.(map[string]any)
	if res["queued"] != true || res["saved"] != false || res["warning"] == nil {
		t.Fatalf("The daemon confirmed a save without the attachment. %v", reply)
	}
}
