package session

import "testing"

func TestReleaseLeavesLinkedHumanMailInInbox(t *testing.T) {
	d, sp := startTestDaemon(t)
	_, w, _ := twoWindowSession(t, d, "work")
	d.SetLinkPolicies(holdAll())
	link := dialLink(t, sp)
	local := dialVerb(t, sp)
	tui := attachTUI(t, sp, "work")
	first := result(t, sendJSON(t, link, 1, map[string]any{"session": "work", "to": w, "from": "human", "from_host": "laptop", "text": "Read the notes"}))
	if first["held"] != true {
		t.Fatal(first)
	}
	check := func() {
		t.Helper()
		for _, it := range attentionItems(t, local) {
			if it["kind"] == AttentionMail && it["held_id"] == first["message_id"] {
				return
			}
		}
		t.Errorf("The Inbox lost held message %v", first["message_id"])
	}
	check()
	second := result(t, sendJSON(t, link, 2, map[string]any{"session": "work", "to": w, "from": "planner", "from_host": "laptop", "text": "Next", "reply_to": first["message_id"]}))
	if second["held"] != true || second["thread_id"] != first["thread_id"] {
		t.Fatal(second)
	}
	result(t, callVerb(t, local, "release-agent-message", map[string]any{"session": "work", "id": second["message_id"], "human_nonce": tui.HumanNonce()}))
	check()
}
