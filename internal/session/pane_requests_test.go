package session

import (
	"encoding/json"
	"testing"
)

func TestPaneRequestHandoff(t *testing.T) {
	sess, id := bareSessionWithWindow(t)
	const request = "f6c67d8c-a5a9-4179-8a02-c31ee731556e"
	if err := sess.mutateState(func(s *SessionState) error { s.Windows[0].OpenRequest = request; return nil }); err != nil {
		t.Fatal(err)
	}
	pushed := sess.GetState()
	pushed.Windows[0].OpenRequest = "other"
	sess.UpdateState(pushed)
	buf, err := json.Marshal(sess.handoffRecord())
	if err != nil {
		t.Fatal(err)
	}
	var rec handoffSession
	if err := json.Unmarshal(buf, &rec); err != nil {
		t.Fatal(err)
	}
	next, err := NewSession("next", &SessionConfig{}, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(next.Stop)
	next.adoptState(rec.State, rec)
	got := next.GetState().Windows[0]
	if got.ID != id || got.OpenRequest != request || got.PTYID != pushed.Windows[0].PTYID {
		t.Fatal("a peer push or upgrade replaced the pane request")
	}
}

func TestPaneRequestNegotiation(t *testing.T) {
	if negotiateFeatures([]string{string(FeaturePasteFrames)}).Has(FeaturePaneRequests) {
		t.Fatal("a legacy connection enabled previews")
	}
	if !negotiateFeatures(featureNames()).Has(FeaturePaneRequests) {
		t.Fatal("pane requests disabled")
	}
}
