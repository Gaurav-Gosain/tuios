package phone_test

import (
	"testing"
	"testing/synctest"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
)

// TestNoCardAllowsWhatIsNotSeen: Allow once shows only while the whole command
// and each line about the risk are on the screen. A tile without room for them
// has one line that opens the question over the tiles. The frames tool goes over
// the other sizes of tile and of text.
func TestNoCardAllowsWhatIsNotSeen(t *testing.T) {
	for _, c := range phonetest.Cards(1, 1.8, 3.12) {
		if c.Name != "risky" && c.Name != "long" && c.Name != "four-risks" || c.Panes != 1 && c.Panes != 6 && c.W > 1000 || c.Panes == 3 || c.Panes == 8 {
			continue
		}
		t.Run(c.String(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				tt := c.OpenWith(true, (*phone.App).ClockView)
				defer tt.Close()
				for _, f := range c.Faults(tt, nil) {
					t.Error(f)
				}
			})
		})
	}
}
