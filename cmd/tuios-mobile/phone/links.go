package phone

import (
	"context"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

const linkEvery = time.Second

type link struct {
	up     bool
	opened uint64
	opens  bool
	n      int
}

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

func (a *App) linkNo(machine string) int { return a.links[machine].n }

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

func (a *App) eachLink(machine string, fn func()) {
	first := true
	ui.Watch(func() int { a.on(); return a.linkNo(machine) }, func(int, int) {
		if !first {
			fn()
		}
		first = false
	})
}

func (a *App) opened(machine string) uint64 {
	if m := a.B.Snapshot().machine(machine); m != nil && m.Up() {
		return max(1, m.State.Opened)
	}
	return 0
}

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
