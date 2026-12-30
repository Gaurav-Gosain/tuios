package main

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// TestKeysAcrossCuts loses the stream at each boundary of a short line, including a write in progress.
func TestKeysAcrossCuts(t *testing.T) {
	for _, cut := range []string{"before", "writing", "unconfirmed", "output", "sleep"} {
		t.Run(cut, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := &decisionWire{done: make(chan struct{})}
				w.reply = strings.NewReader("{\"result\":{}}\n")
				ps, _, err := dc.New(w, nil).OpenPaneStream(nil)
				if err != nil {
					t.Fatal(err)
				}
				up := true
				p := &livePane{ps: ps, changed: func() {}, up: func() bool { return up }}
				if cut == "writing" {
					w.block = make(chan struct{})
				}
				if cut != "before" && cut != "sleep" {
					p.Send([]byte("a"))
					synctest.Wait()
					if cut == "output" {
						p.inputFrame(dc.PaneFrameOutput, []byte("a"))
					}
				}
				up = false
				p.hush()
				synctest.Wait()
				p.Send([]byte("界"))
				if cut == "sleep" {
					p.ParkInput(true)
					<-time.After(time.Hour)
					p.ParkInput(false)
				}
				up = true
				l := &inputLink{}
				l.connect(t, p)
				synctest.Wait()
				p.Send([]byte("b"))
				switch cut {
				case "before", "output":
					l.check(t, p, "界b", "", "")
				case "writing", "unconfirmed":
					l.check(t, p, "", "", "a界b")
				case "sleep":
					l.check(t, p, "", "", "界b")
				}
				if cut == "writing" || cut == "sleep" {
					p.SendUnsent()
					p.SendUnsent()
					expected := "界b"
					if cut == "writing" {
						expected = "a" + expected
					}
					l.check(t, p, expected, "", "")
				}
				if cut == "unconfirmed" && string(w.got) != "a" {
					t.Fatal("missing original write")
				}
			})
		})
	}
}
