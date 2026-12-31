package loom

import "testing"

func TestTagDraftIsVisible(t *testing.T) {
	s := mustSurface(t, `<tml version="1"><state>{"labels":[]}</state><tags name="labels" bind="state.labels"/></tml>`)
	s.Render(60, 12)
	if _, err := s.Paste("alpha"); err != nil {
		t.Fatal(err)
	}
	screenHas(t, s.Render(60, 12), "alpha")
	if got := s.store.Get("/labels").([]any); len(got) != 0 {
		t.Fatal(got)
	}
	if _, err := s.Key("enter"); err != nil {
		t.Fatal(err)
	}
	if got := s.store.Get("/labels").([]any); len(got) != 1 || got[0] != "alpha" {
		t.Fatal(got)
	}
}
