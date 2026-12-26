package session

import (
	"errors"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/harness"
)

func TestStaleMailCannotSubmitAfterPasteOrRetry(t *testing.T) {
	for _, change := range []string{"read", "disabled", "committed", "new arrival", "retry", "focus"} {
		t.Run(change, func(t *testing.T) {
			p := pendingWake(t)
			id := p.mail("first")
			p.fireWake(t)
			e := p.queuedWake(t)
			body, _, ok := e.recheck()
			if !ok {
				t.Fatal("missing claim")
			}
			claim := e.claim
			ctx := withMailGuard(p.d.ctx, func() bool { return p.d.wakeStillCurrent(p.sess.ID, p.window, claim) })
			r := &recordingPane{focus: change == "focus"}
			pastes := []string{body}
			want := 1
			if change == "retry" || change == "focus" {
				p.readNewest(t, id)
				want = 0
				if change == "retry" {
					pastes = nil
				}
			}
			ctx = withSubmitGuard(ctx, func() *verbError {
				switch change {
				case "read":
					p.readNewest(t, id)
				case "disabled":
					p.d.SetMailWake(false)
				case "committed":
					if _, fresh, _ := p.d.agents.takeNotice(p.sess.ID, p.window, true, false); !fresh {
						t.Fatal("missing reset notice")
					}
				case "new arrival":
					p.mail("later")
				}
				return nil
			})
			profile := harness.DefaultInputProfile()
			profile.FocusBeforeSubmit = true
			_, err := submitPastesStamped(ctx, r, pastes, profile, 0, 0)
			got, _ := r.recorded()
			if change == "new arrival" {
				if err != nil || len(got) != 2 || got[1] != "\r" {
					t.Fatalf("later mail interrupted the submission: %q, %v", got, err)
				}
				return
			}
			if !errors.Is(err, errStaleMail) || len(got) != want || want == 1 && got[0] != body {
				t.Fatalf("got %q and %v, want %d writes without Enter", got, err, want)
			}
		})
	}
}
