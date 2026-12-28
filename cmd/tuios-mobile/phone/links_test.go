package phone_test

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

var errOldLink = errors.New("the old link closed")

// lateBackend holds the first read of verb on devbox until finish closes, and has it fail
// then.
type lateBackend struct {
	*phonetest.Backend
	verb   string
	finish chan struct{}

	mu    sync.Mutex
	reads int
}

func (b *lateBackend) late(m, verb string) error {
	if verb != b.verb || m != "devbox" {
		return nil
	}
	b.mu.Lock()
	b.reads++
	first := b.reads == 1
	b.mu.Unlock()
	if !first {
		return nil
	}
	<-b.finish
	return errOldLink
}

func (b *lateBackend) count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.reads
}

func (b *lateBackend) Call(m, verb string, params map[string]any, out any) error {
	if err := b.late(m, verb); err != nil {
		return err
	}
	return b.Backend.Call(m, verb, params, out)
}

func (b *lateBackend) Approval(m, id string) (dc.Approval, error) {
	if err := b.late(m, "approval"); err != nil {
		return dc.Approval{}, err
	}
	return b.Backend.Approval(m, id)
}

func (b *lateBackend) Thread(m, session string) ([]dc.Message, error) {
	if err := b.late(m, "thread"); err != nil {
		return nil, err
	}
	return b.Backend.Thread(m, session)
}

func (b *lateBackend) Transcript(m, session, window, after, before string) (appui.Page, error) {
	if err := b.late(m, "transcript"); err != nil {
		return appui.Page{}, err
	}
	return b.Backend.Transcript(m, session, window, after, before)
}

// TestAReadOfAnOldLinkRunsAgain: each page whose first read fails with the
// connection that it began on reads again as soon as the machine is back. The
// failure comes before that or after it.
func TestAReadOfAnOldLinkRunsAgain(t *testing.T) {
	to := func(page string) func(*rig) { return func(r *rig) { phone.Pages()[page](r.a) } }
	for name, page := range map[string]struct {
		verb string
		open func(*rig)
	}{
		"request": {"approval", func(r *rig) {
			m := r.b.Machines[0]
			r.a.OpenAlert(phone.Row{Machine: m.Name, Agent: &m.State.Agents[0], Item: &m.State.Items[0], State: m.State.Agents[0].State})
		}},
		"conversation": {"transcript", to("talk")},
		"messages":     {"thread", to("messages")},
		"checkpoints":  {"list-checkpoints", to("checkpoints")},
		"changes":      {"review-diff", to("changes")},
		"board":        {"list-tasks", openBoard},
		"new agent":    {"agent-readiness", func(r *rig) { r.tap("New") }},
	} {
		for _, order := range []string{"before", "after"} {
			t.Run(name+" "+order, func(t *testing.T) {
				r := open(t, aPhone, (*phonetest.Backend).AnswerTasks)
				b := &lateBackend{Backend: r.b, verb: page.verb, finish: make(chan struct{})}
				r.a.B = b
				page.open(r)
				r.until("the first read", func() bool { return b.count() > 0 })
				up := r.b.Machines[0]
				link := func(m phone.Machine) {
					r.b.Change(func() { r.b.Machines[0] = m })
					r.a.Redraw()
					r.Advance(frame)
				}
				link(phonetest.Down(up))
				if order == "before" {
					close(b.finish)
					for range 5 {
						time.Sleep(time.Millisecond)
						r.Advance(frame)
					}
					link(up)
				} else {
					link(up)
					close(b.finish)
				}
				for range 40 {
					time.Sleep(time.Millisecond)
					r.Advance(frame)
				}
				if b.count() < 2 {
					t.Fatalf("no other read: %q", r.Texts())
				}
				if strings.Contains(strings.Join(r.Texts(), "\n"), errOldLink.Error()) {
					t.Fatalf("the old failure stays: %q", r.Texts())
				}
			})
		}
	}
}
