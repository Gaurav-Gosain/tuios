package sketch

import (
	"strings"
	"testing"
)

func TestDescriptionIndent(t *testing.T) {
	for _, src := range []string{
		"info\naccDescr {first\n  second\n\t third}",
		"journey\naccDescr {first\n  second\n\t third}\nsection Work\nTask: 5: A",
		"flowchart TD\naccDescr {first\n \n\u00a0second\n\ufeffthird}\nA --> B",
		"sequenceDiagram\naccDescr {first\n \n\u00a0second\n\ufeffthird}\nA->>B: hi",
		"erDiagram\naccDescr {first\n \n\u00a0second\n\ufeffthird}\nCUSTOMER ||--o{ ORDER : places",
	} {
		out, err := Render(src, RenderOptions{})
		if err != nil {
			t.Errorf("%q: %v", src, err)
		} else if !strings.Contains(out.Data, ">first\nsecond\nthird</desc>") {
			t.Errorf("%q: missing description in %.500s", src, out.Data)
		}
	}
}
