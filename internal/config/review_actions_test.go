package config

import "testing"

// TestReviewProblemsNamesEveryOwnKey binds each key that the review overlay
// reads itself, and every one must be a problem.
func TestReviewProblemsNamesEveryOwnKey(t *testing.T) {
	for _, key := range []string{"f", "@", "X", "o", "O", "x", "space", "ctrl+d", "G"} {
		k := &KeybindingsConfig{Review: map[string][]string{ActionReviewStageHunk: {key}}}
		if got := k.ReviewProblems(); len(got) != 1 || got[0].Key != key {
			t.Errorf("%s bound in [keybindings.review] gives %v, want one problem", key, got)
		}
	}
	k := &KeybindingsConfig{Review: getDefaultReviewKeybinds()}
	if got := k.ReviewProblems(); len(got) != 0 {
		t.Errorf("the default keys give %v", got)
	}
}
