package phone

import "testing"

func TestReplyWhileThePreviousPageIsVisible(t *testing.T) {
	r := newTalk(t, 1, 393, 852, Hooks{}, func(b *talkBack) {
		b.m.State.Agents[0].AgentSessionID = "A"
	})
	r.a.start(TabHome, readerAt)
	r.until("the first conversation", func() bool { return r.HasText(lineOf(1)) })
	r.b.set(func(m *Machine) { m.State.Agents[0].AgentSessionID = "B" })
	r.until("the new agent", func() bool { return r.a.sawAgent(readerAt).AgentSessionID == "B" })
	if err := r.Focus("Message reader"); err != nil {
		t.Fatal(err)
	}
	r.Type("For A")
	r.settle()
	r.tap("Send")
	if r.a.draft(talkDraft+readerAt.key()).Peek() != "For A" || len(r.a.out.all()) != 0 {
		t.Fatal("the app took a draft for the previous agent")
	}
}
