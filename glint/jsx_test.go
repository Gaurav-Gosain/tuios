package glint

import (
	"strings"
	"testing"
)

func TestJSXReturn(t *testing.T) {
	cases := []struct {
		src  string
		want []string
	}{
		{"<Button onClick={() => {\n// }\nsave(\"}\");\n}} disabled />", []string{"[c1 // }]", "[nf save]", "[na disabled]"}},
		{"<main>{items.map(x => (\n<Item value={\nx + 1\n} />\n))} tail</main>", []string{"[na value]", "[mi 1]", " tail[p </][nt main]"}},
		{"<section>{/* note\n*/ enabled && (\n<b>\ntext\n</b>\n)}</section>", []string{"[cm */ ]", "[o && ]", "[nt b]", "[nt section][p >]\n[kd const ]"}},
		{"<A title={\n`one\n}`\n} id='x' />", []string{"[sb }`]", "[na id]"}},
	}
	for _, lang := range []string{"jsx", "tsx"} {
		for _, tc := range cases {
			got := dump(ByName(lang), tc.src+"\nconst done = true")
			for _, want := range append(tc.want, "[kd const ]done") {
				if !strings.Contains(got, want) {
					t.Errorf("%s missing %q in\n%s", lang, want, got)
				}
			}
		}
	}
}
