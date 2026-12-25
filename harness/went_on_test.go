package harness

import (
	"strings"
	"testing"
)

// TestAPromptWithTheAgentAtWorkUnderItIsOld: each stored prompt of a harness is
// put above each stored screen of the same harness at work or at rest, as when
// an agent prints a file that holds the words of a prompt. The text below shows
// that the agent went on, so nothing waits.
//
// The files under rules hold one line each and not a screen, so they cannot say
// what stands below what. The fourth stacked screen of Antigravity shows no top
// border and no spinner, so nothing in it proves a box.
//
// Negative control: with wentOn always false, the printed prompts ask.
func TestAPromptWithTheAgentAtWorkUnderItIsOld(t *testing.T) {
	r := testRegistry(t)
	fixtures := loadScreenFixtures(t)
	tried := map[string]int{}
	for _, below := range fixtures {
		if below.want != "working" && (below.want != "idle" || below.box != "empty") || strings.HasPrefix(below.file, "rules/") || below.file == "antigravity-stacked.txt#4" {
			continue
		}
		for _, prompt := range fixtures {
			if prompt.harness != below.harness || prompt.want != "needs_input" {
				continue
			}
			tail := fixtureTail(append(append([]string{}, prompt.screen...), below.screen...), r.ScreenLines(prompt.harness))
			if state, rule, _ := r.Classify(prompt.harness, tail); state == "needs_input" {
				t.Errorf("%s above %s asks by rule %d", prompt.file, below.file, rule)
			}
			tried[prompt.harness]++
		}
	}
	t.Log(tried)
}

// TestAWrappedArrowIsNoMenu: a line break can cut "65 -> 37." so that a row
// starts with "> 37.", which looks like a numbered choice. Only the stem of an
// arrow at the end of the row above says so. A divider, another cursor sign and
// a row with no stem above it still hold the input.
//
// Negative control: with cutArrow always false, the first two cases are forms.
func TestAWrappedArrowIsNoMenu(t *testing.T) {
	r := testRegistry(t)
	rule := strings.Repeat("─", 62)
	for _, c := range []struct {
		above, row string
		form       bool
	}{
		{"  nodes 288 -> 168 and shaped texts 65 -", "  > 37.", false},
		{"  the old map a =", "  > 2. the new map", false},
		{"  nodes 288 -> 168 and shaped texts 65", "  > 37.", true},
		{"  Do you want to make this edit? -", "  ❯ 1. Yes", true},
		{"  ------------------------------", "  > 1. Yes", true},
		{"  -", "  > 1. Yes", true},
		{"  " + rule, "  > 1. Yes", true},
		{"", "  > 1. Yes", true},
	} {
		tail := []string{c.above, c.row, "", rule, "> Read the newest mail", "  and do it.", rule, "        auto · Gemini Neon · high"}
		b := r.ReadMailBox("antigravity", tail, tail, 0)
		if b.Form != c.form || b.Draft == c.form {
			t.Errorf("%q above %q: form %v, draft %v, want form %v", c.above, c.row, b.Form, b.Draft, c.form)
		}
	}
}
