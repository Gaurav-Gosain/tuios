package phone

import (
	"strings"
	"sync"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

type changingTalk struct {
	*talkBack
	started, first, next chan struct{}
	once                 sync.Once
}

func (b *changingTalk) Transcript(m, s, w, after, before string) (appui.Page, error) {
	gate := b.next
	b.once.Do(func() {
		gate = b.first
		close(b.started)
	})
	<-gate
	return b.talkBack.Transcript(m, s, w, after, before)
}

// TestDiscardReplacedRead holds the second read while the first agent's answer arrives.
func TestDiscardReplacedRead(t *testing.T) {
	disk := &keptFiles{}
	r := newTalk(t, 1, 393, 852, disk.hooks(), func(b *talkBack) {
		b.m.State.Agents[0].AgentSessionID = "A"
	})
	b := &changingTalk{talkBack: r.b, started: make(chan struct{}), first: make(chan struct{}), next: make(chan struct{})}
	t.Cleanup(func() { close(b.next) })
	release := sync.OnceFunc(func() { close(b.first) })
	t.Cleanup(release)
	r.a.B = b
	r.a.start(TabHome, readerAt)
	r.until("first read", func() bool {
		select {
		case <-b.started:
			return true
		default:
			return false
		}
	})
	b.set(func(m *Machine) { m.State.Agents[0].AgentSessionID = "B" })
	r.until("replacement", func() bool { return r.a.sawAgent(readerAt).AgentSessionID == "B" })
	release()
	r.until("first result", func() bool { return r.talk().round > 0 })
	r.settle()
	if r.HasText(lineOf(1)) || strings.Contains(string(disk.get(keptTalks)), lineOf(1)) {
		t.Fatal("the app kept the previous agent's lines after the agent changed")
	}
	r.until("new read", func() bool { return r.talk().busy })
}
