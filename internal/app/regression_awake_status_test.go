package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestKeepAwakeTooltipDistinguishesTheStartDelayFromIdle(t *testing.T) {
	m := &OS{}
	for _, tc := range []struct {
		mode          string
		busy, working int
		held          bool
		want          string
	}{
		{config.KeepAwakeBusy, 1, 0, false, "A pane is busy."},
		{config.KeepAwakeBusy, 0, 1, false, "A pane is busy."},
		{config.KeepAwakeBusy, 0, 0, false, "No pane is busy."},
		{config.KeepAwakeAgents, 0, 0, false, "No agent is working."},
		{config.KeepAwakeBusy, 1, 0, true, "The computer stays awake now"},
	} {
		m.keepAwake.p = session.KeepAwakePayload{Mode: tc.mode, Busy: tc.busy, Working: tc.working, Held: tc.held}
		if got := m.keepAwakeLines()[1]; !strings.HasPrefix(got, tc.want) {
			t.Fatalf("Tooltip says %q. Expected %q.", got, tc.want)
		}
	}
}
