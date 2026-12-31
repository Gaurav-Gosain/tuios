package config

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

func TestASCIISetCoversStatesAndHeaders(t *testing.T) {
	prev := theme.ActiveGlyphSetID()
	defer theme.SetActiveGlyphs(prev)
	theme.SetActiveGlyphs("ascii")
	s := DefaultSettings()
	for state, mark := range agentMarkDefaults {
		if got := AgentStateMark(state, false); got != mark.ascii {
			t.Errorf("%s gives %q. Expected %q.", state, got, mark.ascii)
		}
	}
	for _, section := range []string{"sessions", "terminals", "agents", "files", "git"} {
		if got := s.GetRailSectionIcon(section); got == "" || !chromekit.IsASCII(got) {
			t.Errorf("Expected an ASCII icon for %s. Got %q.", section, got)
		}
	}
}
