package phone_test

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const talkField = "Add a message"

func openBilling(t *testing.T, d device, scale float32, prep ...func(*phonetest.Backend)) *rig {
	t.Helper()
	r := openWith(t, d, phone.Hooks{
		Pick:    func(int) ([][]byte, error) { return nil, nil },
		Dictate: func() (string, error) { return "", nil },
	}, prep...)
	r.SetPreferences(ui.Preferences{TextScale: scale})
	m := &r.b.Machines[0]
	r.a.LoadPage(r.Tester, func() {
		r.a.OpenAlert(phone.Row{Machine: m.Name, Agent: &m.State.Agents[2], State: m.State.Agents[2].State})
		r.Frame()
	})
	r.until("the conversation", func() bool {
		return r.HasText("billing-split") && r.named(talkField) && !r.named("Loading the conversation") && r.a.ChatHeight() > 0
	})
	r.settle()
	return r
}

func (r *rig) loseLink() {
	r.b.Change(func() { r.b.Machines[0].Status = dc.TransportStatus{State: dc.TransportDown} })
	r.a.Redraw()
	r.settle()
}

var smallPages = []struct {
	device
	keyboard float32
}{
	{device{"mini", 360, 640, 24, 0, 16, 0}, 300},
	{device{"land", 874, 402, 0, 62, 21, 62}, 200},
}

// TestTheMessageBoxStaysInThePage: on a short page the text field and Send show
// whole, with a plan, a question of another agent, messages that wait, a lost
// link and a long draft over them.
func TestTheMessageBoxStaysInThePage(t *testing.T) {
	long := strings.Repeat("Keep the old name as an alias, and say so in the changelog. ", 8)
	waits := func(b *phonetest.Backend) {
		b.Waiting = []phone.Queued{{ID: "q1", Preview: "When the tests pass, commit it with a short message."}, {ID: "q2", Preview: "Then look at the refund path."}}
	}
	for _, p := range smallPages {
		for _, scale := range []float32{1, 1.3, 1.8} {
			for name, prep := range map[string]func(*phonetest.Backend){"waits": waits, "lost": func(*phonetest.Backend) {}} {
				t.Run(p.name+"/"+name, func(t *testing.T) {
					r := openBilling(t, p.device, scale, prep)
					if name == "lost" {
						r.loseLink()
						if err := r.Focus(talkField); err != nil {
							t.Fatal(err)
						}
						r.Type("Stop after the tests, I want to look at it first.")
						r.settle()
						r.tap("Send")
					}
					r.inPage(p.top, p.h-p.bottom, talkField)
					if err := r.Focus(talkField); err != nil {
						t.Fatal(err)
					}
					r.Type(long)
					r.settle()
					r.inPage(p.top, p.h-p.bottom, talkField, "Send")
					r.SetInsets(p.top, p.right, p.keyboard, p.left)
					r.settle()
					r.inPage(p.top, p.h-p.keyboard, talkField, "Send")
				})
			}
		}
	}
}

func (r *rig) inPage(top, end float32, names ...string) {
	r.t.Helper()
	for _, name := range names {
		n, ok := r.AccessNamed(name)
		if !ok {
			r.t.Errorf("%q does not show", name)
			continue
		}
		if b := n.Bounds; b.Y < top || b.Y+b.H > end+0.5 || b.H < 40 {
			r.t.Errorf("%q is from %.0f to %.0f, the page is from %.0f to %.0f", name, b.Y, b.Y+b.H, top, end)
		}
	}
}

// TestShortPageOpensTheMessagesThatWait: a short page shows only how many
// messages wait, and a tap shows them with their buttons.
func TestShortPageOpensTheMessagesThatWait(t *testing.T) {
	const text = "Stop after the tests."
	for _, p := range smallPages {
		t.Run(p.name, func(t *testing.T) {
			r := openBilling(t, p.device, 1.8)
			r.loseLink()
			if err := r.Focus(talkField); err != nil {
				t.Fatal(err)
			}
			r.Type(text)
			r.settle()
			r.tap("Send")
			if r.named("Delete: " + text) {
				t.Fatal("the message shows whole on a short page")
			}
			r.tap("1 message waits")
			r.tap("Edit: " + text)
			if r.named("Close") || r.named("1 message waits") {
				t.Errorf("the sheet stays: %q", r.Texts())
			}
			r.inPage(p.top, p.h-p.bottom, talkField, "Send")
		})
	}
}

// TestTheMessageBoxMovesWithTheKeyboard: the message box goes in small steps to
// its new place, and comes back the same way.
func TestTheMessageBoxMovesWithTheKeyboard(t *testing.T) {
	for _, d := range []device{aPhone, aTablet} {
		t.Run(d.name, func(t *testing.T) {
			r := openBilling(t, d, 1)
			place := func() float32 {
				b, ok := r.AccessNamed(talkField)
				if !ok {
					t.Fatal("the message box is away")
				}
				return b.Bounds.Y
			}
			start := place()
			for _, bottom := range []float32{320, d.bottom} {
				from := place()
				r.SetInsets(d.top, d.right, bottom, d.left)
				var at []float32
				for range 40 {
					r.Advance(frame)
					at = append(at, place())
				}
				way := at[len(at)-1] - from
				if way*way < 200*200 {
					t.Fatalf("the message box goes from %.0f to %.0f", from, at[len(at)-1])
				}
				last, steps := from, 0
				for _, y := range at {
					if (y-last)*way < 0 || (y-last)/way > 0.35 {
						t.Fatalf("the message box jumps from %.0f to %.0f: %.0f", last, y, at)
					}
					if y != last {
						steps++
					}
					last = y
				}
				if steps < 8 {
					t.Errorf("the message box goes there in %d steps: %.0f", steps, at)
				}
			}
			if got := place(); got != start {
				t.Errorf("the message box ends at %.0f, not at %.0f", got, start)
			}
		})
	}
}
