package loom

import "testing"

func TestClickRenderedChoice(t *testing.T) {
	for _, field := range []string{`radio`, `radio dir="row"`, `toggle-group`} {
		t.Run(field, func(t *testing.T) {
			s := mustSurface(t, `<tml version="1"><state>{"v":"Alpha","opts":["Alpha","Beta"]}</state><`+field+` name="v" bind="state.v" options="state.opts" pad="1"/></tml>`)
			buf := s.Render(60, 12)
			for y := 0; y < buf.Height(); y++ {
				for x := 0; x < buf.Width(); x++ {
					if buf.uvAt(x, y).Content != "B" {
						continue
					}
					if _, err := s.Mouse(Mouse{X: x, Y: y, Button: MouseLeft, Action: Press}); err != nil {
						t.Fatal(err)
					}
					if got := s.store.Get("/v"); got != "Beta" {
						t.Errorf("Click selected %v. Expected Beta.", got)
					}
					return
				}
			}
			t.Fatalf("The second choice is missing from %q", buf.String())
		})
	}
}
