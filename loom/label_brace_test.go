package loom

import (
	"strings"
	"testing"
)

func TestLiteralBracesInLabels(t *testing.T) {
	s := mustSurface(t, `<tml version="1"><col><text>{{city}}</text><stat label="{{city}}" value="2"/><stat label="{{city}} {3}" value="4"/></col></tml>`)
	got := s.Render(60, 10).String()
	if strings.Contains(got, "{{") || strings.Contains(got, "}}") || strings.Count(got, "{city}") != 3 || !strings.Contains(got, "{city} 3") {
		t.Fatalf("literal braces in text and labels gave %q", got)
	}
}
