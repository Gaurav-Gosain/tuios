//go:build loom_nomermaid

package loom

import (
	"strings"
	"testing"

	"tuios.dev/tml"
)

func TestMermaidWithoutSketchShowsTheSource(t *testing.T) {
	doc, err := tml.Parse([]byte("<tml version=\"1\"><mermaid>graph TD\n  A --> B</mermaid></tml>"), nil)
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := s.Render(90, 6).String()
	if !strings.Contains(got, "does not draw diagrams") || !strings.Contains(got, "A --> B") {
		t.Fatalf("the frame is:\n%s", got)
	}
}
