package session

import "testing"

func TestHostUndoRespectsMute(t *testing.T) {
	a, _, _ := lifecycleStore(t)
	a.hostApply("build", AttentionOpened, AttentionItem{ID: "m1", Session: "work", Kind: AttentionMail, Seq: 1})
	if _, ok := a.dismiss("build:m1"); !ok {
		t.Fatal("Dismiss failed")
	}
	a.setHostMuted("build", true)
	if _, e := a.restore("build:m1"); e != nil {
		t.Fatal(e)
	}
	if len(openItems(t, a)) != 0 {
		t.Error("Restore showed mail from a muted host")
	}
	a.setHostMuted("build", false)
	if len(openItems(t, a)) != 1 {
		t.Error("Unmute lost the restored mail")
	}
}
