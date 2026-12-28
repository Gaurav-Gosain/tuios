package phone_test

import (
	"fmt"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// TestTheTabOfTheConversationShows: from a conversation to its terminal, the
// page slides in and the tab of that terminal shows whole, wherever it is in the
// row.
func TestTheTabOfTheConversationShows(t *testing.T) {
	for _, place := range []int{0, 3, 8} {
		t.Run(fmt.Sprint(place), func(t *testing.T) {
			r := openBilling(t, aPhone, 1, func(b *phonetest.Backend) {
				agent := b.Machines[0].State.Agents[2]
				for i := range 9 {
					w := dc.WindowRow{ID: fmt.Sprintf("x%d", i), DisplayName: fmt.Sprintf("terminal-%d", i)}
					if i == place {
						w = dc.WindowRow{ID: agent.Window, DisplayName: agent.Name}
					}
					b.Panes = append(b.Panes, w)
				}
			})
			r.tap("Terminal")
			r.settle()
			r.settle()
			i, ok := r.AccessByRole(ui.RoleTab, "billing-split")
			if !ok {
				t.Fatalf("no tab: %q", r.Texts())
			}
			if u := i.UnclippedBounds; u.X < 0 || u.X+u.W > aPhone.w {
				t.Errorf("the tab is at %v", u)
			}
		})
	}
}
