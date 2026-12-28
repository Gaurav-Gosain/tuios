package phone

import (
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func TestContextAfterEmptyReply(t *testing.T) {
	r := askApp(t, 393, 852)
	r.b.prompt = dc.Prompt{Found: true, PromptID: "p1", Message: "Which name?", Actions: []string{"text"}}
	r.b.talk = appui.Page{Cursor: "c1", Entries: []appui.Entry{
		{ID: "n", Role: "assistant", Kind: "text", Text: "Which name?"},
	}}
	r.items(question("q1"))
	r.settle()
	r.a.Open(Route{Kind: routeItem, Machine: "devbox", Session: "web", Window: "w1", Label: "q1"}, false)
	r.settle()
	r.until("first read", func() bool {
		c := r.a.talks[readerAt.key()]
		return c != nil && c.conv.Cursor() == "c1" && r.HasText("Which name?")
	})
	if r.HasText("Before this") {
		t.Fatal("The page repeats the question.")
	}
	r.b.mu.Lock()
	r.b.prompt = dc.Prompt{Found: true, PromptID: "p2", Message: "Which city?", Actions: []string{"text"}}
	r.b.mu.Unlock()
	r.Advance(promptEvery)
	r.until("second prompt", func() bool { return r.HasText("Which city?") })
	r.set(func(m *Machine) {
		r.b.talk = appui.Page{Cursor: "c2"}
		m.State.Grown = map[string]uint64{"w1": 2}
	})
	r.until("empty reply", func() bool { return r.a.talks[readerAt.key()].conv.Cursor() == "c2" })
	r.settle()
	if !r.HasText("Before this") || !r.HasText("Open the conversation") {
		t.Fatalf("The page lost the previous message. Check the title comparison. %q", r.Texts())
	}
}

type delayedTranscript struct {
	*talkBack
	resume chan struct{}
	calls  atomic.Int32
}

func (b *delayedTranscript) Transcript(m, s, w, after, before string) (appui.Page, error) {
	if after != "" {
		<-b.resume
		return appui.Page{Cursor: "next"}, nil
	}
	return b.talkBack.Transcript(m, s, w, after, before)
}

func (b *delayedTranscript) Thread(string, string) ([]dc.Message, error) {
	b.calls.Add(1)
	return []dc.Message{{From: "w3", To: "w1", Session: "web", Text: "Checked.", SentAt: 2_000_000}}, nil
}

func TestHelperAfterEmptyReply(t *testing.T) {
	r := newTalk(t, 2, 393, 852, Hooks{}, func(b *talkBack) {
		b.m.State.Agents[1].StartedBy = &dc.PaneRef{Window: "w1"}
		b.entries[0].Role, b.entries[0].At, b.entries[1].At = "user", 1, 3
	})
	b := &delayedTranscript{talkBack: r.b, resume: make(chan struct{})}
	resume := sync.OnceFunc(func() { close(b.resume) })
	defer resume()
	r.a.B = b
	r.a.start(TabHome, readerAt)
	c := r.talk()
	r.until("initial thread", func() bool { return c.mail.byReply != nil && !c.mail.busy })
	before := b.calls.Load()
	r.b.mark(2)
	r.a.Redraw()
	r.until("thread before transcript", func() bool {
		return c.busy && b.calls.Load() > before && !c.mail.busy
	})
	r.b.set(func(m *Machine) {
		helper := m.State.Agents[1]
		helper.Window, helper.Name = "w3", "tester"
		m.State.Agents = append(slices.Clone(m.State.Agents), helper)
	})
	r.a.Redraw()
	r.until("two helpers", func() bool { return len(r.a.helpers(readerAt)) == 2 })
	resume()
	r.until("empty reply", func() bool { return c.conv.Cursor() == "next" })
	r.settle()
	r.until("message above the reply", func() bool { return len(c.mail.byReply["2"]) == 1 })
}
