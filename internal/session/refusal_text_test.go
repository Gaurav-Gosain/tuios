package session

import (
	"strings"
	"testing"
)

// TestARefusedClientReadsWholeSentences: a client of the client protocol gets
// the refusal and its detail in one text, with a full stop between them.
func TestARefusedClientReadsWholeSentences(t *testing.T) {
	d, sp, _, _, worker := scopeFixture(t)
	agentCaller(t, d, "b", worker)
	limits := agentChildGrants
	d.manager.grants.set(worker, &limits)
	d.setApprovalPeer(func(*connState) (bool, string) { return true, worker })
	for typ, payload := range map[MessageType]any{
		MsgAttach:         &AttachPayload{SessionName: "b", Width: 80, Height: 24},
		MsgExecuteCommand: &ExecuteCommandPayload{SessionName: "b", CommandType: "x"},
	} {
		c := &boundsClient{conn: dialVerb(t, sp).conn}
		c.send(t, typ, payload)
		var p ErrorPayload
		if err := c.await(t, MsgError).ParsePayload(&p); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(p.Message, ". Pane ") || strings.Contains(p.Message, "..") {
			t.Errorf("the two sentences run together: %s", p.Message)
		}
	}
	if got := withDetail("Refused.", "Do this."); got != "Refused. Do this." {
		t.Error(got)
	}
}
