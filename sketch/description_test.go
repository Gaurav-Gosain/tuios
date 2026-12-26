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

func TestDiagramMetadata(t *testing.T) {
	for _, tc := range []struct{ header, body string }{
		{"info", ""},
		{"cynefin-beta", "complex\ncomplicated\nclear\nchaotic"},
		{"gitGraph", "commit"},
		{"packet", "+8: \"Size\""},
		{"pie", "\"Dogs\" : 3"},
		{"radar-beta", "axis a, b, c\ncurve x{1, 2, 3}"},
		{"treemap-beta", "\"A\"\n    \"Item\": 1"},
		{"treeView-beta", "    \"packages\"\n        \"src\""},
		{"wardley-beta", "size [800, 1000]"},
	} {
		t.Run(tc.header, func(t *testing.T) {
			src := "---\ntitle: Fallback\n---\n" + tc.header + "\n"
			labels := "accTitle:  Screen   title\naccDescr:  Diagram   description\n"
			for _, title := range []string{"", "title Override\n"} {
				out := renderSVG(t, src+title+labels+tc.body, RenderOptions{})
				want := "Fallback"
				if title != "" {
					want = "Override"
				}
				for _, fragment := range []string{want, ">Screen title</title>", ">Diagram description</desc>"} {
					if !strings.Contains(out, fragment) {
						t.Errorf("missing %q in %.450s", fragment, out)
					}
				}
			}
		})
	}
}
