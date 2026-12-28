package phone_test

import (
	"slices"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const answerLater = "devbox is not connected. You can answer when it connects again."

// TestAPaneWithoutALinkTakesNoAnswer: a question over a pane that lost its
// connection has no answers, and says when they come back.
func TestAPaneWithoutALinkTakesNoAnswer(t *testing.T) {
	for _, d := range []device{aPhone, aTablet} {
		r := open(t, d)
		phone.Pages()["pane"](r.a)
		r.settle()
		if !r.named("Allow once") {
			t.Fatalf("%s: no answers: %q", d.name, r.Texts())
		}
		for _, lost := range []bool{true, false} {
			why := ""
			if lost {
				why = phone.Offline
			}
			r.b.LosePanes(why)
			r.settle()
			if r.named("Allow once") == lost || r.HasText(answerLater) != lost {
				t.Fatalf("%s: lost is %v: %q", d.name, lost, r.Texts())
			}
		}
	}
}

// TestAQuestionStaysOffTryAgain: while the machine of the terminal does not
// answer, a question waits at the bottom of the screen.
func TestAQuestionStaysOffTryAgain(t *testing.T) {
	for _, d := range []device{aPhone, aTablet} {
		r := open(t, d, func(b *phonetest.Backend) {
			b.Machines[0] = phonetest.Down(b.Machines[0])
			b.Fail = phonetest.ErrOffline
		})
		r.a.SetTab(phone.TabTerminal)
		r.until("the page", func() bool { return r.named("Try again") })
		for range 60 {
			r.Advance(16 * time.Millisecond)
		}
		if at := r.starts("flaky-tests asks a question").Bounds; at.Y < d.h*0.75 || at.Y+at.H > d.h {
			t.Errorf("%s: the question is at %v", d.name, at)
		}
	}
}

// TestAVisiblePaneIsSeen: a question of a pane that shows beside the chosen one
// is on the screen, so it brings no notification.
func TestAVisiblePaneIsSeen(t *testing.T) {
	r := twoPanes(t)
	panes, _ := r.b.Windows("devbox", "web")
	i := slices.IndexFunc(panes, func(w dc.WindowRow) bool { return w.DisplayName == "shell" })
	if i < 0 {
		t.Fatalf("no shell in %+v", panes)
	}
	ask := func(id, window string) dc.AttentionItem {
		return dc.AttentionItem{ID: id, Kind: dc.AttentionQuestion, Session: "web", Window: window, Name: "beta", Summary: "Which port?"}
	}
	r.b.Change(func() {
		r.b.Machines[0].State.Items = []dc.AttentionItem{ask("beside", panes[i].ID), ask("away", "w99")}
	})
	r.a.Redraw()
	r.pass(time.Second)
	for id, want := range map[string]bool{"beside": true, "away": false} {
		if on, known := r.a.OnScreen("devbox", id); on != want || !known {
			t.Errorf("%s: on the screen %v, known %v", id, on, known)
		}
	}
	r.a.SetTab(phone.TabMore)
	r.pass(time.Second)
	if on, _ := r.a.OnScreen("devbox", "beside"); on {
		t.Error("the question is on the screen of More")
	}
}
