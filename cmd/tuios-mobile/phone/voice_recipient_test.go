package phone

import "testing"

func TestDictationKeepsTheOriginalRecipient(t *testing.T) {
	h := (&keptFiles{}).hooks()
	h.Dictate = func() (string, error) { return "Review the plan", nil }
	r := newTalk(t, 1, 320, 568, h, func(b *talkBack) { b.m.State.Agents[0].AgentSessionID = "first" })
	r.a.B = nextPage{r.b}
	r.a.start(TabHome, readerAt)
	r.until("first conversation", func() bool { return r.HasText(lineOf(1)) })
	r.a.form.kept.Voice = true
	r.a.speakTo(readerAt)
	key := talkDraft + readerAt.key()
	r.until("dictated words", func() bool { return r.a.draft(key).Peek() == "Review the plan" })
	if err := r.a.saveDrafts(); err != nil {
		t.Fatal(err)
	}
	boot := New(r.b, h, Settings{})
	if got := boot.draftTo[boot.draft(key)]; got.window != "w1" || got.agent.AgentSessionID != "first" {
		t.Errorf("The saved draft has recipient %v.", got)
	}
	r.b.set(func(m *Machine) { m.State.Agents[0].AgentSessionID = "second" })
	r.b.grow(1)
	r.b.mark(2)
	r.until("second conversation", func() bool { return r.HasText(lineOf(2)) })
	r.settle()
	r.tap("Send")
	if r.b.called("queue Review the plan") || len(r.a.out.all()) != 0 || r.a.draft(key).Peek() != "Review the plan" {
		t.Fatal("The dictated message left its conversation.")
	}
}
