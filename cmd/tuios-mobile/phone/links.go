package phone

import (
	"context"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

// linkEvery is how often work without a page looks for a connection.
const linkEvery = time.Second

// link is the connection to a machine. n is another number for each one.
type link struct {
	up bool
	// opened is the mark of the event stream. A connection opens it once, so
	// another mark later is another connection, also when the app saw no end of
	// the first.
	opened uint64
	opens  bool
	n      int
}

// countLinks numbers the connections that the last snapshot shows.
func (a *App) countLinks() {
	for _, m := range a.snap.Machines {
		l := a.links[m.Name]
		moved := l.opened != m.State.Opened
		switch {
		case m.Up() && !l.up:
			l.n++
			l.opens = !moved
		case m.Up() && moved && !l.opens:
			l.n++
		case moved:
			l.opens = false
		}
		l.up, l.opened = m.Up(), m.State.Opened
		a.links[m.Name] = l
	}
}

// linkNo is the number of the last connection to a machine.
func (a *App) linkNo(machine string) int { return a.links[machine].n }

// fetch reads from a machine and gives done what it got, on the main thread. A
// read can fail because its connection ended. When another connection is there
// by then, fetch reads again by itself. When none is, done gets the failure, and
// eachLink says when to read again. Call it on the main thread.
func fetch[T any](a *App, machine string, read func() (T, error), done func(T, error)) {
	began := a.linkNo(machine)
	go func() {
		got, err := read()
		a.later(func() {
			if err != nil && a.links[machine].up && a.linkNo(machine) != began {
				fetch(a, machine, read, done)
				return
			}
			done(got, err)
		})
	}()
}

// eachLink runs fn for each new connection to a machine while the page shows.
func (a *App) eachLink(machine string, fn func()) {
	first := true
	ui.Watch(func() int { a.on(); return a.linkNo(machine) }, func(int, int) {
		if !first {
			fn()
		}
		first = false
	})
}

// opened is the mark of the connection to a machine, and 0 while there is none.
// It is safe on any goroutine.
func (a *App) opened(machine string) uint64 {
	if m := a.B.Snapshot().machine(machine); m != nil && m.Up() {
		return max(1, m.State.Opened)
	}
	return 0
}

// newLink waits for a connection when the one that began is gone, and says
// whether another one is there to read on. It is for work that no page waits
// for, on its own goroutine.
func (a *App) newLink(ctx context.Context, machine string, began *uint64) bool {
	was := *began
	for {
		now := a.opened(machine)
		if now != 0 && now != was {
			*began = now
			return true
		}
		if now != 0 {
			return false
		}
		was = 0
		select {
		case <-ctx.Done():
			return false
		case <-time.After(linkEvery):
		}
	}
}
