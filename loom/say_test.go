package loom

import (
	"strings"
	"testing"
	"time"

	"tuios.dev/tml"
)

func TestTallyAndSay(t *testing.T) {
	doc, _, err := tml.Check([]byte(`<tml version="1">
  <state>{"cups": [{"time": "9 am", "cups": 5}, {"time": "10 am", "cups": 7}]}</state>
  <col>
    <text>{state.cups[len(state.cups)-1].cups} of {len(state.cups)}</text>
    <button key="n" on-press="tally('state.cups', 'time', 'cups', 1); say('One more!')">Now</button>
    <button key="t" on-press="tally('state.cups', 'time', 'cups', 10, '10 am')">Ten</button>
    <button key="x" on-press="tally('state.cups', 'cups', 'cups', 1)">No</button>
  </col>
</tml>`), nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 22, 10, 20, 0, 0, time.UTC)
	s, err := New(doc, &Options{Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	show := func() string { return s.Render(40, 8).String() }
	press := func(key string) {
		t.Helper()
		res, err := s.Key(key)
		if err != nil || len(res.Effects) != 0 {
			t.Fatal(res, err)
		}
	}
	show()
	press("n")
	if out := show(); !strings.Contains(out, "8 of 2") || !strings.Contains(out, "One more!") {
		t.Fatal(out)
	}
	wait, ok := s.NextFrame()
	if !ok || wait <= 0 {
		t.Fatal(wait, ok)
	}
	now = now.Add(wait)
	if out := show(); strings.Contains(out, "One more!") {
		t.Fatal(out)
	}
	if _, ok := s.NextFrame(); ok {
		t.Fatal("a still surface wants no frame")
	}
	press("n")
	if out := show(); !strings.Contains(out, "9 of 2") || !strings.Contains(out, "One more!") {
		t.Fatalf("the same message does not show again:\n%s", out)
	}
	now = now.Add(time.Hour)
	press("n")
	if out := show(); !strings.Contains(out, "1 of 3") {
		t.Fatal(out)
	}
	press("t")
	if v := s.State()["cups"].([]any)[1].(map[string]any)["cups"]; v != 19.0 {
		t.Fatal(v)
	}
	if _, err := s.Key("x"); err == nil {
		t.Fatal("a tally with no times to go by must fail")
	}
}
