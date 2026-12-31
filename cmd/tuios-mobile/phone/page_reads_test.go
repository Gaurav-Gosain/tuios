package phone

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type pageReads struct {
	*talkBack
	threads, checkpoints atomic.Int32
	delay, fresh         chan struct{}
}

func (b *pageReads) reply(n int32) (string, error) {
	if b.delay != nil {
		switch n {
		case 2:
			<-b.delay
		case 3:
			<-b.fresh
		case 4:
			return "", errors.New("read failed")
		}
	}
	return "Result " + itoa(int(n)), nil
}

func (b *pageReads) Thread(string, string) ([]dc.Message, error) {
	n := b.threads.Add(1)
	text, err := b.reply(n)
	return []dc.Message{{ID: 1, Text: text}}, err
}

func (b *pageReads) Call(_, verb string, _ map[string]any, out any) error {
	if verb != "list-checkpoints" {
		return errors.New("unexpected call: " + verb)
	}
	n := b.checkpoints.Add(1)
	label, err := b.reply(n)
	out.(*struct {
		Checkpoints []checkpoint `json:"checkpoints"`
	}).Checkpoints = []checkpoint{{N: int(n), Label: label}}
	return err
}

func checkPageReads(t *testing.T, kind routeKind, w, h float32) {
	r := newTalk(t, 2, w, h, Hooks{})
	b := &pageReads{talkBack: r.b}
	r.SetClipboard("")
	r.a.B = b
	count := b.threads.Load
	if kind == routeCheckpoints {
		count = b.checkpoints.Load
	}
	r.a.start(TabHome, readerAt)
	r.until("chat", func() bool { return r.HasText(lineOf(2)) })
	to := readerAt
	to.Kind = kind
	open := func() { r.a.Open(to, false) }
	check := func(name string, change func(), visible bool) {
		t.Helper()
		before := count()
		change()
		for range 5 {
			r.Advance(100 * time.Millisecond)
			synctest.Wait()
		}
		if visible {
			r.until(name, func() bool { return count() > before })
			if got := count() - before; got != 1 {
				t.Errorf("%s made %d immediate reads, want 1", name, got)
			}
			return
		}
		for range 25 {
			r.Advance(time.Second)
			synctest.Wait()
		}
		if got := count() - before; got != 0 {
			t.Errorf("%s made %d hidden reads", name, got)
		}
	}
	check("open", open, true)
	r.Advance(listEvery)
	r.until("second poll", func() bool { return count() >= 2 })
	check("Back", func() { r.a.back() }, false)
	check("reopen", open, true)
	check("switch tabs", func() { r.a.SetTab(TabMore) }, false)
	check("return", func() { r.a.SetTab(TabHome) }, true)
	check("background", func() { r.a.SetAway(true) }, false)
	check("foreground", func() { r.a.SetAway(false) }, true)
	link := func(up bool) {
		r.b.set(func(m *Machine) {
			m.State.Up = up
			m.Status.State = dc.TransportDown
			if up {
				m.Status.State = dc.TransportUp
				m.State.Opened++
			}
		})
		r.a.Redraw()
	}
	other := to
	other.Window, other.Title = "w2", "finisher"
	check("second agent", func() { r.a.Open(other, false) }, true)
	check("first agent", func() { r.a.back() }, true)
	check("disconnect", func() { link(false) }, false)
	check("reconnect", func() { link(true) }, true)
}

func checkListsOutOfSight(t *testing.T) {
	for name, kind := range map[string]routeKind{"Messages": routeThread, "Checkpoints": routeCheckpoints} {
		t.Run(name+"/phone", WithWorkers(func(t *testing.T) { checkPageReads(t, kind, 393, 852) }))
		t.Run(name+"/tablet", WithWorkers(func(t *testing.T) { checkPageReads(t, kind, 1194, 834) }))
	}
}

func TestLatePageRead(t *testing.T) {
	for name, kind := range map[string]routeKind{"Messages": routeThread, "Checkpoints": routeCheckpoints} {
		t.Run(name, WithWorkers(func(t *testing.T) {
			r := openTalk(t, 2, 393, 852)
			r.SetClipboard("")
			b := &pageReads{talkBack: r.b, delay: make(chan struct{}), fresh: make(chan struct{})}
			release := sync.OnceFunc(func() { close(b.delay) })
			defer release()
			finish := sync.OnceFunc(func() { close(b.fresh) })
			defer finish()
			r.a.B = b
			count := b.threads.Load
			if kind == routeCheckpoints {
				count = b.checkpoints.Load
			}
			to := readerAt
			to.Kind = kind
			open := func() { r.a.Open(to, false) }
			open()
			shows := func(n int) bool { return r.HasText("Result " + itoa(n)) }
			r.until("first list", func() bool { return shows(1) })
			r.Advance(listEvery)
			r.until("pending read", func() bool { return count() == 2 })
			r.a.back()
			r.Frame()
			open()
			r.until("return read", func() bool { return count() >= 3 })
			r.settle()
			if !shows(1) {
				t.Fatal("the previous list disappeared during refresh")
			}
			finish()
			r.until("new list", func() bool { return shows(3) })
			release()
			for range 5 {
				r.Advance(100 * time.Millisecond)
				synctest.Wait()
			}
			if !shows(3) || shows(2) {
				t.Fatal("late response replaced the list")
			}
			r.a.Redraw()
			r.settle()
			if count() != 3 {
				t.Fatal("a snapshot refresh started another poll")
			}
			r.Advance(listEvery)
			r.until("failed poll", func() bool { return count() >= 4 })
			r.settle()
			if !shows(3) || count() != 4 {
				t.Fatalf("after failure, got %d reads and %q", count(), r.Texts())
			}
			r.Advance(listEvery)
			r.until("retry", func() bool { return shows(5) })
			if count() != 5 {
				t.Fatalf("got %d reads, want 5", count())
			}
		}))
	}
}
