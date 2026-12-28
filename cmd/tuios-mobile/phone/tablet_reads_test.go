package phone

import (
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type tabletRead struct {
	kind                     routeKind
	machine, session, window string
	reply                    chan string
}

type tabletReads struct {
	*talkBack
	reads chan tabletRead
	done  chan struct{}
}

func (b *tabletReads) read(kind routeKind, machine, session, window string) string {
	reply := make(chan string)
	b.reads <- tabletRead{kind, machine, session, window, reply}
	select {
	case text := <-reply:
		return text
	case <-b.done:
		return ""
	}
}

func (b *tabletReads) Thread(machine, session string) ([]dc.Message, error) {
	text := b.read(routeThread, machine, session, "")
	return []dc.Message{{ID: 1, To: "w1", Text: text}}, nil
}

func (b *tabletReads) Call(machine, verb string, params map[string]any, out any) error {
	if verb != "list-checkpoints" {
		return errors.New("unexpected call: " + verb)
	}
	text := b.read(routeCheckpoints, machine, params["session"].(string), params["window"].(string))
	out.(*struct {
		Checkpoints []checkpoint `json:"checkpoints"`
	}).Checkpoints = []checkpoint{{N: 1, Label: text}}
	return nil
}

func TestTabletListsAfterHiddenRename(t *testing.T) {
	for name, kind := range map[string]routeKind{"Messages": routeThread, "Checkpoints": routeCheckpoints} {
		for _, layout := range []string{"split", "other tab", "history"} {
			t.Run(name+"/"+layout, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) { checkHiddenRename(t, kind, layout) })
			})
		}
	}
}

func checkHiddenRename(t *testing.T, kind routeKind, layout string) {
	r := newTalk(t, 2, 1280, 800, Hooks{}, func(b *talkBack) {
		b.m.State.Sessions = []dc.SessionRow{{Name: "web", ID: "s1"}}
		b.m.State.Refreshed = talkNow
	})
	b := &tabletReads{r.b, make(chan tabletRead, 8), make(chan struct{})}
	defer close(b.done)
	r.a.B = b
	read := func(session string) chan string {
		t.Helper()
		synctest.Wait()
		if n := len(b.reads); n != 1 {
			t.Fatalf("got %d reads, want one for %s", n, session)
		}
		got := <-b.reads
		window := ""
		if kind == routeCheckpoints {
			window = "w1"
		}
		if got.kind != kind || got.machine != "devbox" || got.session != session || got.window != window {
			t.Fatalf("unexpected read for %s: %+v", session, got)
		}
		return got.reply
	}
	quiet := func(when string) {
		t.Helper()
		synctest.Wait()
		if n := len(b.reads); n != 0 {
			t.Fatalf("%d unexpected reads %s", n, when)
		}
	}
	finish := func(reply chan string, text string) {
		reply <- text
		synctest.Wait()
		r.Frame()
	}
	to := readerAt
	to.Kind = kind
	r.a.start(TabHome, to)
	r.settle()
	finish(read("web"), "Saved web")
	if !r.HasText("Saved web") || !r.HasText("finisher") {
		t.Fatalf("missing the list or its page: %q", r.Texts())
	}
	thread := r.a.talks[to.key()]
	switch layout {
	case "split":
		r.Advance(5 * time.Second)
	case "other tab":
		r.a.start(TabProjects, to)
		r.settle()
		finish(read("web"), "Saved web")
		r.tap("Home")
	case "history":
		other := readerAt
		other.Window, other.Title = "w2", "finisher"
		r.a.Open(other, false)
		r.settle()
		r.a.Open(to, false)
		r.settle()
	}
	late := read("web")
	r.tap("More")
	if r.a.tab.Peek() != TabMore || r.a.leaving.Peek() != noTab {
		t.Fatal("More did not finish opening")
	}
	used := thread.used
	b.set(func(m *Machine) {
		m.State.Sessions = []dc.SessionRow{{Name: "site", ID: "s1"}}
		m.State.Agents = slices.Clone(m.State.Agents)
		for i := range m.State.Agents {
			m.State.Agents[i].Session = "site"
		}
		m.State.Refreshed = talkNow.Add(time.Second)
	})
	r.a.Redraw()
	r.Frame()
	to.Session = "site"
	if r.a.talks[to.key()] != thread || thread.r.Session != "site" || thread.used == used {
		t.Fatal("the hidden page did not rebuild with the same conversation")
	}
	r.Advance(10 * time.Second)
	quiet("while More is open")
	r.tap("Home")
	fresh := read("site")
	if !r.HasText("Saved web") {
		t.Fatal("the saved list disappeared during the read")
	}
	r.Advance(2 * time.Second)
	finish(fresh, "Saved site")
	if !r.HasText("Saved site") {
		t.Fatalf("the new list did not show: %q", r.Texts())
	}
	r.Advance(4900 * time.Millisecond)
	quiet("before five seconds after completion")
	r.Advance(100 * time.Millisecond)
	finish(read("site"), "Updated site")
	finish(late, "Late web")
	if !r.HasText("Updated site") || r.HasText("Late web") {
		t.Fatalf("after the old reply: %q", r.Texts())
	}
	quiet("after the old reply")
}
