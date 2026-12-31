package loom

import "testing"

func TestPressNumberButton(t *testing.T) {
	s := mustSurface(t, `<tml version="1"><state>{"v":2}</state><number name="v" bind="state.v"/></tml>`)
	buf := s.Render(60, 12)
	for y := 0; y < buf.Height(); y++ {
		for x := 0; x < buf.Width(); x++ {
			if buf.uvAt(x, y).Content != "+" {
				continue
			}
			if _, err := s.Mouse(Mouse{X: x, Y: y, Action: Press, Button: MouseLeft}); err != nil {
				t.Fatal(err)
			}
			if got := s.store.Get("/v"); got != float64(3) {
				t.Fatal(got)
			}
			return
		}
	}
	t.Fatal("The plus button is missing.")
}
