package phone_test

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func TestChoiceCenters(t *testing.T) {
	r := open(t, smallPages[0].device, func(b *phonetest.Backend) {
		b.Prompts = map[string]dc.Prompt{"w3": {Found: true, PromptID: "which", Message: b.Machines[0].State.Items[1].Summary, Actions: []string{"choose"}, Options: []dc.PromptOption{{N: 1, Label: "Fix"}, {N: 2, Label: "Quarantine"}}}}
	})
	r.SetPreferences(ui.Preferences{TextScale: 2})
	r.a.OpenAlert(phone.BuildInbox(r.b.Machines, "").Waiting[0])
	r.shows("Fix")
	r.settle()
	badge, ok := r.Find("1")
	label := r.box("Fix")
	if dy := badge.Center().Y - label.Center().Y; !ok || dy > 1 || dy < -1 {
		t.Errorf("Badge %v and label %v", badge, label)
	}
	r.Advance(phone.AskSettle)
	r.tap("Fix")
	r.until("one answer", func() bool { return r.did("answer") })
}
