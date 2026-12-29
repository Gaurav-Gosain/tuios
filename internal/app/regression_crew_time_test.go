package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestCrewTimeAtNarrowWidths(t *testing.T) {
	m := crewMapOS(t, 100, 35, crewStar(3))
	m.crewSetLayout(config.AgentsMapTime)
	m.Inbox.ck.mp.glide = crewGlide{}
	for _, w := range []int{20, 22, 23, 24, 100} {
		m.Width = w
		frame := crewFrame(m)
		if strings.Contains(frame, "Enlarge the window.") != (w < 24) {
			t.Fatalf("Unexpected time view at %d columns.", w)
		}
	}
}
