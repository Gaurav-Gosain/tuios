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
