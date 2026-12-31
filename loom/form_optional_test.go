package loom

import "testing"

func TestEmptyOptionalField(t *testing.T) {
	for attr, want := range map[string]int{"": 1, ` required="false"`: 1, ` required="true"`: 0} {
		s := mustSurface(t, `<tml version="1"><form on-submit="close('sent')"><input name="note"`+attr+`/><button submit="true" key="enter">Send</button></form></tml>`)
		s.Render(60, 12)
		res, err := s.Key("enter")
		if err != nil || len(res.Effects) != want {
			t.Errorf("%q: %+v %v", attr, res, err)
		}
	}
}
