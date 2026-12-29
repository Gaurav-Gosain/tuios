package phone

import "testing"

// TestSavedReplyNeedsID keeps the draft when an old cache has no conversation ID.
func TestSavedReplyNeedsID(t *testing.T) {
	disk := &keptFiles{}
	h := disk.hooks()
	if err := h.Keep(keptTalks, []byte(`[{"Machine":"devbox","Session":"web","Window":"w1","Title":"reader","Harness":"claude-code","Lines":[{"ID":"one","Role":"assistant","Text":"Alpha asks."}]}]`)); err != nil {
		t.Fatal(err)
	}
	gate := make(chan struct{})
	t.Cleanup(func() { close(gate) })
	r := newTalk(t, 0, 393, 852, h, func(b *talkBack) {
		b.m.State.Agents[0].AgentSessionID = "B"
	})
	r.a.B = &slowTalks{r.b, gate}
	r.a.start(TabHome, readerAt)
	r.until("saved conversation", func() bool { return r.HasText("Alpha asks.") })
	if err := r.Focus("Message reader"); err != nil {
		t.Fatal(err)
	}
	r.Type("Only for Alpha")
	r.settle()
	r.tap("Send")
	if r.a.draft(talkDraft+readerAt.key()).Peek() != "Only for Alpha" || len(r.a.out.all()) != 0 {
		t.Fatal("Send took the draft from a saved conversation without an ID")
	}
}
