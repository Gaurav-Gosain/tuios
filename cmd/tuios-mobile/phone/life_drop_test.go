package phone

import (
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
)

type lifeBackend struct {
	artBackend
	opened []*lifeView
}

type lifeView struct {
	artPane
	fits   [][2]int
	closes int
}

func (b *lifeBackend) OpenPane(string, string, string, func()) Pane {
	p := &lifeView{artPane: artPane{termview.New(80, 24, termview.Palette{}, nil)}}
	b.opened = append(b.opened, p)
	return p
}

func (p *lifeView) Fit(cols, rows int) { p.fits = append(p.fits, [2]int{cols, rows}) }
func (p *lifeView) Close()             { p.closes++ }

func TestLifeLastView(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		b := &lifeBackend{}
		a := &App{B: b, term: newTerminals(), after: func(d time.Duration, f func()) func() {
			timer := time.AfterFunc(d, func() {
				mu.Lock()
				defer mu.Unlock()
				f()
			})
			return func() { timer.Stop() }
		}}
		r := Route{Machine: "m", Session: "s", Window: "w"}
		p := a.pane(r)
		v, last := &paneView{}, &paneView{}
		p.show(v)
		p.show(last)
		p.Fit(80, 24)
		p.hide(v)
		first := b.opened[0]
		if len(first.fits) != 1 || a.pane(r) != p {
			t.Fatal("the first hide changed the shared pane")
		}
		at := time.Now()
		p.hide(last)
		if len(first.fits) != 2 || first.fits[1] != [2]int{} {
			t.Fatal("the last hide did not clear the fit")
		}
		time.Sleep(2*time.Second - time.Nanosecond)
		synctest.Wait()
		mu.Lock()
		early := first.closes != 0 || a.openOf(r) != p
		mu.Unlock()
		if early {
			t.Fatal("the pane retired before two seconds")
		}
		time.Sleep(time.Nanosecond)
		synctest.Wait()
		if first.closes != 1 || a.openOf(r) != nil {
			t.Fatal("the last view did not remove and close the pane")
		}
		next := a.pane(r)
		if next == p || len(b.opened) != 2 || a.openOf(r) != next {
			t.Fatal("the route did not get a new pane")
		}
		t.Logf("fits=%v drop=%v close=%d opens=%d replacement=%t", first.fits, time.Since(at), first.closes, len(b.opened), a.openOf(r) == next)
		next.Close()
	})
}
