package loom

import "testing"

func TestNavigationClicks(t *testing.T) {
	for _, tc := range []struct {
		node, mark string
		want       any
	}{
		{`<pagination pages="3" bind="state.v"/>`, "2", float64(2)},
		{`<breadcrumb items='["Home","Work"]' on-select="set('state.v', event.item)"/>`, "H", "Home"},
	} {
		s := mustSurface(t, `<tml version="1"><state>{"v":1}</state>`+tc.node+`</tml>`)
		buf := s.Render(60, 10)
		found := false
		for y := 0; y < buf.Height() && !found; y++ {
			for x := 0; x < buf.Width(); x++ {
				if buf.uvAt(x, y).Content != tc.mark {
					continue
				}
				if _, err := s.Mouse(Mouse{X: x, Y: y, Action: Press, Button: MouseLeft}); err != nil {
					t.Fatal(err)
				}
				found = true
				break
			}
		}
		if got := s.store.Get("/v"); !found || got != tc.want {
			t.Errorf("Click on %s gave %v. Expected %v.", tc.node, got, tc.want)
		}
	}
}
