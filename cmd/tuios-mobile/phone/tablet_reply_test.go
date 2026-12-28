package phone

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type sessionReads struct{ *tabletReads }

func (b sessionReads) Thread(machine, session string) ([]dc.Message, error) {
	text := b.read(routeThread, machine, session, "")
	window := "w1"
	if session == "docs" {
		window = "w3"
	}
	return []dc.Message{
		{ID: 1, From: "peer", To: window, Text: text},
		{ID: 2, From: window, To: "peer", Text: "Sent " + text},
		{ID: 3, From: "peer", Text: "Broadcast " + text},
		{ID: 4, From: "peer", To: "other", Text: "Private " + text},
	}, nil
}

func (b sessionReads) next(t *testing.T, to Route) chan string {
	t.Helper()
	synctest.Wait()
	if n := len(b.reads); n != 1 {
		t.Fatalf("got %d reads, want one for %s/%s", n, to.Session, to.Window)
	}
	got := <-b.reads
	window := to.Window
	if to.Kind == routeThread {
		window = ""
	}
	if got.kind != to.Kind || got.machine != to.Machine || got.session != to.Session || got.window != window {
		t.Fatalf("got %+v for %+v", got, to)
	}
	return got.reply
}

func checkTabletList(t *testing.T, r *talkRig, to Route, text string) {
	t.Helper()
	if at, ok := r.a.peekTop(); !ok || at != to || !r.HasText(text) {
		t.Fatalf("want %q on %+v, got %+v with %q", text, to, at, r.Texts())
	}
	mail := &r.a.talks[to.key()].mail
	if to.Kind == routeCheckpoints {
		if len(mail.checkpoints) != 1 || mail.checkpoints[0].N != 1 || mail.checkpoints[0].Label != text {
			t.Fatalf("unexpected checkpoint: %+v", mail.checkpoints)
		}
		return
	}
	if len(mail.messages) != 3 || r.HasText("Private "+text) {
		t.Fatalf("wrong messages for %s: %+v", to.Window, mail.messages)
	}
	for i, want := range []string{text, "Sent " + text, "Broadcast " + text} {
		if m := mail.messages[i]; m.ID != int64(i+1) || m.Text != want || !r.HasText(want) {
			t.Fatalf("want %q, got %+v with %q", want, m, r.Texts())
		}
	}
}

func TestTabletListReplyOrder(t *testing.T) {
	for name, kind := range map[string]routeKind{"Messages": routeThread, "Checkpoints": routeCheckpoints} {
		for _, tab := range []Tab{TabHome, TabMore} {
			for _, first := range []string{"site", "docs"} {
				t.Run(name+"/"+tabs[tab].label+"/"+first+" first", func(t *testing.T) {
					synctest.Test(t, func(t *testing.T) { checkTabletReplyOrder(t, kind, tab, first) })
				})
			}
		}
	}
}

func checkTabletReplyOrder(t *testing.T, kind routeKind, tab Tab, first string) {
	r := newTalk(t, 2, 1280, 800, Hooks{}, func(b *talkBack) {
		b.m.State.Sessions = []dc.SessionRow{{Name: "web", ID: "s1"}}
		b.m.State.Refreshed = talkNow
	})
	b := sessionReads{&tabletReads{r.b, make(chan tabletRead, 8), make(chan struct{})}}
	defer close(b.done)
	r.a.B = b
	finish := func(reply chan string, text string) time.Time {
		reply <- text
		synctest.Wait()
		at := r.Now()
		r.Frame()
		return at
	}
	to := readerAt
	to.Kind = kind
	r.a.start(TabHome, to)
	r.settle()
	completed := finish(b.next(t, to), "Original")
	frame := r.Now().Sub(completed)
	checkTabletList(t, r, to, "Original")
	thread := r.a.talks[to.key()]
	r.Advance(5 * time.Second)
	web := b.next(t, to)
	if tab == TabMore {
		r.tap("More")
	}
	b.set(func(m *Machine) {
		m.State.Sessions = []dc.SessionRow{{Name: "site", ID: "s1"}, {Name: "docs", ID: "s2"}}
		m.State.Agents = slices.Clone(m.State.Agents)
		for i := range m.State.Agents {
			m.State.Agents[i].Session = "site"
		}
		m.State.Agents = append(m.State.Agents, dc.Agent{Session: "docs", Window: "w3", Name: "writer", Harness: readerAt.Harness, State: dc.AgentIdle})
		m.State.Refreshed = talkNow.Add(time.Second)
	})
	r.a.Redraw()
	web <- "Late web"
	synctest.Wait()
	if len(r.a.pending) == 0 || thread.r.Session != "web" {
		t.Fatal("the rename and reply did not wait for the same frame")
	}
	r.Frame()
	to.Session = "site"
	if r.a.talks[to.key()] != thread || thread.r.Session != "site" {
		t.Fatal("the rename lost the conversation")
	}
	if tab == TabMore {
		synctest.Wait()
		if len(b.reads) != 0 {
			t.Fatal("a hidden page read the new session")
		}
		r.tap("Home")
	}
	site := b.next(t, to)
	checkTabletList(t, r, to, "Original")
	docs := to
	docs.Session, docs.Window, docs.Title = "docs", "w3", "writer"
	r.a.Open(docs, false)
	r.settle()
	fresh := b.next(t, docs)
	if first == "site" {
		finish(site, "Late site")
		if r.HasText("Late site") || r.HasText("Original") {
			t.Fatal("the new session showed the previous session's text")
		}
	}
	r.Advance(time.Second)
	completed = finish(fresh, "Current")
	checkTabletList(t, r, docs, "Current")
	if first == "docs" {
		r.Advance(time.Second)
		finish(site, "Late site")
		checkTabletList(t, r, docs, "Current")
	}
	for _, elapsed := range []time.Duration{4900 * time.Millisecond, 5 * time.Second} {
		r.Advance(elapsed - r.Now().Sub(completed) - frame)
		synctest.Wait()
		if got := r.Now().Sub(completed); got != elapsed {
			t.Fatalf("checked at %v, want %v", got, elapsed)
		}
		if elapsed < 5*time.Second && len(b.reads) != 0 {
			t.Fatal("the next read started early")
		}
	}
	finish(b.next(t, docs), "Replacement")
	checkTabletList(t, r, docs, "Replacement")
	if r.HasText("Current") {
		t.Fatal("the old text stayed on the page")
	}
	r.a.back()
	r.settle()
	checkTabletList(t, r, to, "Original")
	finish(b.next(t, to), "Returned")
	checkTabletList(t, r, to, "Returned")
}
