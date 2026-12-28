package main

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func TestInputHiddenStalledPaste(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := openPostedAt(t, 402, 874, nil)
		w, p := r.backendUI.stream, r.backend.p
		w.block = make(chan struct{})
		defer close(w.block)
		r.postFrame(t, dc.PaneFrameOutput, "\x1b[?2004h")
		raw := strings.Repeat("x", refusalBudget-12)
		r.paste(t, raw)
		start := r.hide(t)
		r.step(3 * time.Second)
		r.closes(t, w, start, 0)
		if p.writing != dc.PaneStreamMaxInput || len(p.input) != refusalBudget-p.writing {
			t.Fatal("the first write did not stall with seven frames queued")
		}
		r.step(11 * time.Second)
		r.step(20 * time.Second)
		t.Logf("hidden=%s writes=%d received=%d kept=%d closes=%d opens=%d", r.Now().Sub(start), w.writes, len(w.got), len(p.late), w.closes.Load(), w.opens.Load())
		if w.closes.Load() != 1 || w.stops.Load() != 0 || w.opens.Load() != 1 || w.writes != 1 || len(w.got) != 0 || string(p.late) != "\x1b[200~"+raw+"\x1b[201~" || len(p.input)+p.writing != 0 {
			t.Fatal("the stalled paste did not survive the cleanup timer")
		}
		r.app.SetTab(phone.TabHome)
		r.step(3 * time.Second)
		if !r.HasText("The text may have arrived (256 KB). Check the pane before you send.") || w.writes != 1 || len(w.got) != 0 || len(p.late) != refusalBudget {
			t.Fatal("reopening lost the warning or changed the waiting paste")
		}
	})
}

func TestInputPostedBusyWarning(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := openPostedAt(t, 402, 874, nil)
		p := r.backend.p
		p.Send([]byte("AB"))
		synctest.Wait()
		for range 2 {
			r.postFrame(t, dc.PaneFrameError, `{"code":"busy","accepted":1}`)
			if !r.HasText("The pane refused the text. Check the pane before you send.") || string(p.late) != "B" {
				t.Fatal("missing refusal warning or waiting text")
			}
		}
	})
}
