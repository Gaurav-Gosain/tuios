package daemonclient

import "testing"

// TestTitlesDropOnlySpinnerFrames: two frames of a spinner are one title, and
// every other change of a title is news.
func TestTitlesDropOnlySpinnerFrames(t *testing.T) {
	var titles Titles
	for i, step := range []struct {
		window, title string
		moved         bool
	}{
		{"a", "⠂ Fix the test", true},
		{"a", "⠐ Fix the test", false},
		{"a", "⠐ Fix the test", false},
		{"b", "⠂ Fix the test", true},
		{"a", "✳ Fix the test", true},
		{"a", "⠂ Fix the test", true},
		{"a", "⠐ Fix the docs", true},
		{"a", "Fix the docs", true},
		{"a", "", true},
		{"a", "◐ Build", true},
		{"a", "◓ Build", false},
		{"a", "Build 10%", true},
		{"a", "Build 11%", true},
	} {
		if got := titles.Moved(step.window, step.title); got != step.moved {
			t.Errorf("step %d, %q: moved is %v", i, step.title, got)
		}
	}
	titles.Forget("b")
	if !titles.Moved("b", "⠐ Fix the test") {
		t.Error("a window that closed keeps its title")
	}
	titles.Reset()
	if !titles.Moved("a", "Build 11%") {
		t.Error("a reset keeps titles")
	}
}

// TestSubscribeParamsForAnOlderDaemon: an older daemon refuses steady_titles, so
// it does not get it.
func TestSubscribeParamsForAnOlderDaemon(t *testing.T) {
	for _, d := range []*DaemonHandshake{nil, {Expect: true}} {
		if p := SubscribeParams(d, []string{EventBell}); len(p) != 1 {
			t.Errorf("an older daemon gets %v", p)
		}
	}
	if p := SubscribeParams(&DaemonHandshake{SteadyTitles: true}, nil); p["steady_titles"] != true {
		t.Errorf("a daemon that takes steady_titles gets %v", p)
	}
}
