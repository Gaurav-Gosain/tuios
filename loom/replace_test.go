package loom

import (
	"testing"

	"tuios.dev/tml"
)

func TestReplaceIncrementalMatchesFullRender(t *testing.T) {
	cases := []struct {
		name string
		a, b string
		want int // max built boxes on incremental render (0 means fallback allowed)
	}{
		{
			name: "stat label shorter",
			a:    benchEditorDesign(20, "Alpha"),
			b:    benchEditorDesign(20, "Beta"),
			want: 1,
		},
		{
			name: "stat label longer",
			a:    benchEditorDesign(20, "Beta"),
			b:    benchEditorDesign(20, "LongerLabel"),
			want: 1,
		},
		{
			name: "plain text change",
			a:    `<tml version="1"><col><text>Hello</text><text>World</text></col></tml>`,
			b:    `<tml version="1"><col><text>Hello</text><text>Changed</text></col></tml>`,
			want: 1,
		},
		{
			name: "identical document builds nothing",
			a:    benchEditorDesign(20, "Same"),
			b:    benchEditorDesign(20, "Same"),
			want: 0,
		},
		{
			name: "structural change falls back cleanly",
			a:    `<tml version="1"><col><text>A</text></col></tml>`,
			b:    `<tml version="1"><col><text>A</text><text>B</text></col></tml>`,
			want: 0,
		},
		{
			name: "binding change falls back cleanly",
			a:    `<tml version="1"><state>{"n": 42}</state><col><stat label="A" value="1"/></col></tml>`,
			b:    `<tml version="1"><state>{"n": 42}</state><col><stat label="A" value="{state.n}"/></col></tml>`,
			want: 0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			docA, _, err := tml.Check([]byte(tc.a), nil)
			if err != nil {
				t.Fatal(err)
			}
			docB, _, err := tml.Check([]byte(tc.b), nil)
			if err != nil {
				t.Fatal(err)
			}

			inc, err := New(docA, nil)
			if err != nil {
				t.Fatal(err)
			}
			inc.Render(150, 44)
			if err := inc.Replace(docB, true); err != nil {
				t.Fatal(err)
			}
			got := inc.Render(150, 44).String()
			if tc.want > 0 && inc.stats.built > tc.want {
				t.Fatalf("incremental replace built %d boxes, want <= %d", inc.stats.built, tc.want)
			}

			fresh, err := New(docB, nil)
			if err != nil {
				t.Fatal(err)
			}
			want := fresh.Render(150, 44).String()
			if got != want {
				t.Fatalf("incremental render differs from fresh render:\ngot:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}
