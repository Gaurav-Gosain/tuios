package loom

import (
	"testing"

	"tuios.dev/tml"
)

func TestRunAndRefreshComeBackAsEffects(t *testing.T) {
	src := `<tml version="1">
  <state>{"branch": "main"}</state>
  <data bind="state.log" cmd="git log"/>
  <button key="g" on-press="run('state.out', ['git', 'log', state.branch]); refresh('state.log')">Go</button>
</tml>`
	doc, _, err := tml.Check([]byte(src), nil)
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.Render(40, 5)
	res, err := s.Key("g")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Effects) != 2 {
		t.Fatalf("got %d effects, want run and refresh: %+v", len(res.Effects), res.Effects)
	}
	run, ref := res.Effects[0], res.Effects[1]
	argv, _ := run.Value.([]any)
	if run.Action != "run" || run.Name != "state.out" || len(argv) != 3 || argv[2] != "main" {
		t.Errorf("run effect is %+v", run)
	}
	if ref.Action != "refresh" || ref.Name != "state.log" {
		t.Errorf("refresh effect is %+v", ref)
	}
}
