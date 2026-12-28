package main

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func TestInputParkQuietPaste(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLifeLink(t, nil)
		defer l.finish()
		p := l.open()
		first := l.wire(1)
		paste := "\x1b[200~" + strings.Repeat("界", 1<<16) + "\x1b[201~"
		p.Send([]byte(paste))
		synctest.Wait()
		if string(first.input) != paste {
			t.Fatal("first stream did not receive the paste")
		}
		p.ParkInput(true)
		time.Sleep(30 * time.Second)
		synctest.Wait()
		first.checkClosed(t)
		if len(l.streams) != 1 || string(p.late) != paste || len(p.held) != 0 {
			t.Fatal("paused pane lost the copy or reconnected")
		}
		p.ParkInput(false)
		next := l.wire(2)
		time.Sleep(12 * time.Second)
		synctest.Wait()
		if string(p.late) != paste || len(next.input) != 0 {
			t.Fatal("reopening changed or replayed the paste")
		}
		p.DropUnsent()
		synctest.Wait()
		if len(p.late)+len(next.input) != 0 {
			t.Fatal("discard sent or retained input")
		}
	})
}

func TestInputBusyAfterLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, l := &livePane{changed: func() {}}, &inputLink{}
		l.connect(t, p)
		text := strings.Repeat("A", 8*dc.PaneStreamMaxInput) + "B"
		p.Send([]byte(text))
		l.check(t, p, text, "", "")
		p.Send(make([]byte, pendingInputMax))
		if _, saved, _ := p.InputState(); !saved {
			t.Fatal("missing copy decision")
		}
		for _, discard := range []bool{false, true} {
			p.inputFrame(dc.PaneFrameError, []byte(`{"code":"busy","accepted":262144}`))
			p.DismissInputLimit(discard)
			l.check(t, p, text, "", "B")
			if pending, saved, notice := p.InputState(); !pending || saved || notice == "" {
				t.Fatal("a stale decision or repeated reply hid the refusal")
			}
		}
		p.DropUnsent()
		if pending, _, notice := p.InputState(); pending || notice != "" {
			t.Fatal("discard kept the refusal")
		}
	})
}
