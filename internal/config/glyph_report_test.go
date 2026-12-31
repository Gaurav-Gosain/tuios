package config

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

func TestReportIncludesEveryGlyphRole(t *testing.T) {
	s := DefaultSettings()
	got := s.GlyphsForSet("unicode")
	for _, role := range theme.GlyphRoleNames() {
		if _, ok := got[role]; !ok {
			t.Errorf("The report omits %s.", role)
		}
	}
	named := theme.ResolveGlyphSet("unicode")
	if got["marker"] != named.Marker || got["section_files"] != named.SectionFiles {
		t.Errorf("The reported marks differ from the set. Got %v.", got)
	}
}
