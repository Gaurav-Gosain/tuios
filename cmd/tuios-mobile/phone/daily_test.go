package phone_test

import (
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func TestByProjectVisibleAfterPairing(t *testing.T) {
	l := newLens("")
	r := pairRig(t, device{name: "tablet", w: 1024, h: 768, top: 24, bottom: 20}, l.hooks(), &pairing{state: dc.TransportUp})
	r.SetPreferences(ui.Preferences{TextScale: 1.6})
	r.settle()
	l.code.Set("tuios://pair?x")
	r.waits("studio is connected.")
	r.settle()
	end := r.box("Open Home").Y
	b, ok := r.Find("By project")
	if !ok || b.H < 24 || b.Y+b.H > end-12 {
		t.Fatalf("By project at %v, Open Home at %g", b, end)
	}
	r.ClickAt(b.Center())
	r.settle()
	if r.a.Settings().HomeView != "projects" {
		t.Error("By project is not selectable")
	}
}

func TestDailyAlert(t *testing.T) {
	for _, d := range []device{anIPhone, aTablet} {
		for _, kind := range []string{"text", "choose", "decision"} {
			t.Run(d.name+"/"+kind, func(t *testing.T) {
				r := open(t, d, func(b *phonetest.Backend) {
					p := dc.Prompt{Found: true, PromptID: "q", Message: b.Machines[0].State.Items[1].Summary, Actions: []string{kind}}
					if kind == "choose" {
						p.Options = []dc.PromptOption{{N: 1, Label: "Fix"}, {N: 2, Label: "Quarantine"}}
					}
					b.Prompts = map[string]dc.Prompt{"w3": p}
				})
				r.a.SetTab(phone.TabMore)
				r.a.SetAway(true)
				r.settle()
				box := phone.BuildInbox(r.b.Machines, "")
				row := box.Waiting[0]
				if kind == "decision" {
					row = *box.Decision
				}
				r.a.SetAway(false)
				r.a.OpenAlert(row)
				r.Advance(100 * time.Millisecond)
				if kind == "decision" {
					if n, ok := r.AccessNamed("Allow once"); ok && !n.Disabled {
						t.Error("Allow once looks active while taps do nothing")
					}
					r.settle()
					r.Advance(phone.AskSettle)
					r.tap("Allow once")
					r.until("decision", func() bool { return r.did("decide") })
					return
				}
				if kind == "text" {
					r.waits("Answer flaky-tests")
				} else {
					r.waits("Fix")
				}
				r.settle()
				r.Advance(phone.AskSettle)
				if on, _ := r.TextInputActive(); on != (kind == "text") {
					t.Fatalf("input active %v for %s", on, kind)
				}
				if kind == "text" {
					r.Type("Fix it.")
					r.tap("Send")
				} else {
					r.tap("Fix")
				}
				r.until("answer", func() bool { return r.did("answer") })
				if len(r.called("answer")) != 1 {
					t.Error("the answer went twice")
				}
			})
		}
	}
}
func TestDailyPhoto(t *testing.T) {
	pic := pngOf(t, 240, 180)
	for _, d := range []device{anIPhone, aTablet} {
		r := openWith(t, d, phone.Hooks{Pick: func(int) ([][]byte, error) { return [][]byte{pic}, nil }}, (*phonetest.Backend).AnswerStarts)
		r.tap("New")
		r.SetInsets(d.top, 0, 306, 0)
		r.settle()
		r.tap("Add photos")
		r.until("the photo", func() bool { return r.named("Remove the picture") })
		r.sees("More")
	}
}
func TestDailySendOneNote(t *testing.T) {
	r := openReview(t, anIPhone, 0, phonetest.Added("token.go", 1, 14))
	r.press("Added line 2: text 2 of token.go")
	r.press("Write note")
	r.Type("Keep the old format.")
	r.settle()
	r.press("Send note")
	r.until("send the note", func() bool { return len(r.arrived()) == 1 })
	if !strings.Contains(r.arrived()[0], "Keep the old format.") || len(r.kept()) != 0 {
		t.Fatalf("sent %q, kept %v", r.arrived(), r.kept())
	}
}
func TestDailySendKeepsOtherNotesSeparate(t *testing.T) {
	r := openReview(t, anIPhone, 0, phonetest.Added("token.go", 1, 14))
	r.writeNote("token.go", 2, "First note.")
	r.press(r.line("token.go", 4))
	r.press("Write note")
	r.Type("Second note.")
	r.settle()
	r.hides("Send note")
	r.sees("Save note")
}
