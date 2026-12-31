package session

import "testing"

func TestHostUndoTracksLink(t *testing.T) {
	a, _, _ := lifecycleStore(t)
	a.hostApply("build", AttentionOpened, AttentionItem{ID: "m1", Session: "work", Kind: AttentionMail, Seq: 1})
	if _, ok := a.dismiss("build:m1"); !ok {
		t.Fatal("Dismiss failed")
	}
	a.hostStale("build", 123)
	it, e := a.restore("build:m1")
	if e != nil || !it.Stale || it.SeenAt != 123 {
		t.Fatalf("Restore returned stale=%v seenAt=%d err=%v", it.Stale, it.SeenAt, e)
	}
}
