package phone_test

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func TestCompactAnswer(t *testing.T) {
	for _, choice := range []bool{false, true} {
		r := open(t, smallPages[0].device, func(b *phonetest.Backend) {
			p := dc.Prompt{Found: true, PromptID: "which", Message: b.Machines[0].State.Items[1].Summary, Actions: []string{"text"}}
			if choice {
				p.Actions = []string{"choose"}
				p.Options = []dc.PromptOption{{N: 1, Label: "Fix"}, {N: 2, Label: "Quarantine"}}
			}
			b.Prompts = map[string]dc.Prompt{"w3": p}
		})
		r.SetPreferences(ui.Preferences{TextScale: 2})
		r.settle()
		if choice {
			r.a.OpenAlert(phone.BuildInbox(r.b.Machines, "").Waiting[0])
		} else {
			r.tap("Answer")
		}
		r.until("the question", func() bool { return r.named("Fix") || r.named("Answer flaky-tests") || r.named("Conversation menu") })
		r.settle()
		if on, _ := r.TextInputActive(); on == choice {
			t.Errorf("choice %t has keyboard %t", choice, on)
		}
		r.Advance(phone.AskSettle)
		if choice {
			r.tap("Fix")
		} else {
			r.Type("Check the retry.")
			r.settle()
			r.tap("Send")
		}
		r.until("one answer", func() bool { return len(r.called("answer")) == 1 })
	}
}
