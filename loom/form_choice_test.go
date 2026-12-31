package loom

import "testing"

func TestSubmitInitialChoice(t *testing.T) {
	for _, kind := range []string{"select", "toggle-group"} {
		s := mustSurface(t, `<tml version="1"><state>{"colors":["Blue","Red"]}</state><form on-submit="close(form.tint)"><`+kind+` name="tint" options="state.colors" required="true"/><button submit="true" key="enter">Send</button></form></tml>`)
		screenHas(t, s.Render(60, 12), "Blue")
		res, err := s.Key("enter")
		if err != nil || len(res.Effects) != 1 || res.Effects[0].Value != "Blue" {
			t.Errorf("%s: %+v %v", kind, res, err)
		}
	}
}
