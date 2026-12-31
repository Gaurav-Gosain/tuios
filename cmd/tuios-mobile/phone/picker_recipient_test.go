package phone

import "testing"

func TestFilePickerKeepsTheConversationThatOpenedIt(t *testing.T) {
	h := (&keptFiles{}).hooks()
	r := newTalk(t, 1, 320, 568, h, func(b *talkBack) { b.m.State.Agents[0].AgentSessionID = "first" })
	r.a.B = nextPage{r.b}
	r.a.start(TabHome, readerAt)
	r.until("the first conversation", func() bool { return r.HasText(lineOf(1)) })
	picker := r.a.plusOf(readerAt)
	picker.begin("Adding a file")
	r.b.set(func(m *Machine) { m.State.Agents[0].AgentSessionID = "second" })
	r.b.grow(1)
	r.b.mark(2)
	r.until("the second conversation", func() bool { return r.HasText(lineOf(2)) })
	picker.end(nil, []sentFile{{Machine: readerAt.Machine, Path: "notes.txt", Name: "notes.txt"}}, "")
	x := r.a.attachedAt(readerAt)
	r.until("the saved file", func() bool { return x.busy == "" && x.id != "" })
	if got := New(r.b, h, Settings{}).attachedAt(readerAt).target.agent.AgentSessionID; got != "first" {
		t.Errorf("The phone saved the file for %q.", got)
	}
	r.settle()
	r.tap("Send")
	if r.b.called("queue notes.txt") || x.id == "" {
		t.Fatal("The file left its original conversation.")
	}
}
