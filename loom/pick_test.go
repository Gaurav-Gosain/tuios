package loom

import (
	"encoding/json"
	"testing"
)

// TestPickKeys checks that each kit input takes its keys and writes its
// value to the state path it binds.
func TestPickKeys(t *testing.T) {
	cases := []struct {
		name, field string
		keys        []string
		want        string
	}{
		{"toggle", `<toggle name="v" bind="state.v"/>`, []string{"space"}, `true`},
		{"checkbox", `<checkbox name="v" bind="state.v" value="true"/>`, []string{"enter"}, `false`},
		{"radio", `<radio name="v" bind="state.v" options="state.opts"/>`, []string{"down", "down"}, `"b"`},
		{"toggle-group", `<toggle-group name="v" bind="state.v" options="state.opts"/>`, []string{"right", "right", "right"}, `"c"`},
		{"select", `<select name="v" bind="state.v" options="state.opts"/>`, []string{"right"}, `"b"`},
		{"number", `<number name="v" bind="state.v" min="0" max="5" step="2" value="1"/>`, []string{"up", "up", "up"}, `5`},
		{"slider", `<slider name="v" bind="state.v" min="0" max="10" step="1" value="4"/>`, []string{"left"}, `3`},
		{"date", `<date name="v" bind="state.v" value="2026-12-31"/>`, []string{"right", "down"}, `"2027-01-08"`},
		{"tags", `<tags name="v" bind="state.v"/>`, []string{"a", "p", "i", "enter", "x", "enter", "backspace"}, `["api"]`},
		{"combobox", `<combobox name="v" bind="state.v" options="state.opts"/>`, []string{"c", "enter"}, `"c"`},
		{"pagination", `<pagination bind="state.v" pages="3"/>`, []string{"right", "right", "right"}, `3`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := mustSurface(t, `<tml version="1"><state>{"opts": ["a", "b", "c"]}</state>`+c.field+`</tml>`)
			s.Render(60, 12)
			for _, k := range c.keys {
				if _, err := s.Key(k); err != nil {
					t.Fatal(err)
				}
				s.Render(60, 12)
			}
			got, _ := json.Marshal(s.store.State()["v"])
			if string(got) != c.want {
				t.Errorf("state.v is %s, want %s", got, c.want)
			}
		})
	}
}

// TestAccordionOpens checks that enter opens the section under the cursor
// and closes the one that was open.
func TestAccordionOpens(t *testing.T) {
	s := mustSurface(t, `<tml version="1"><state>{"faq": [{"title": "One", "body": "first body"}, {"title": "Two", "body": "second body"}]}</state><accordion items="state.faq" open="1"/></tml>`)
	screenHas(t, s.Render(40, 10), "first body")
	for _, k := range []string{"down", "enter"} {
		if _, err := s.Key(k); err != nil {
			t.Fatal(err)
		}
	}
	buf := s.Render(40, 10)
	screenHas(t, buf, "second body")
	if rowWith(buf, "first body") >= 0 {
		t.Error("the first section is still open")
	}
}
