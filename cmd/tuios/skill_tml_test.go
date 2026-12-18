package main

import (
	"regexp"
	"testing"

	"tuios.dev/tml"
)

// TestSkillTMLBlocksValidate checks every TML block of the tml and kit topics as
// tml-open would. An agent copies these blocks, so one that fails would teach
// the error the topic exists to prevent.
func TestSkillTMLBlocksValidate(t *testing.T) {
	for _, topic := range []string{"tml", "kit"} {
		checkTMLBlocks(t, topic)
	}
}

func checkTMLBlocks(t *testing.T, topic string) {
	t.Helper()
	text := skillText(t, topic)
	blocks := regexp.MustCompile("(?s)```xml\n(.*?)```").FindAllStringSubmatch(text, -1)
	if len(blocks) == 0 {
		t.Fatalf("the %s topic has no xml block to check", topic)
	}
	lim := tml.DefaultLimits()
	for i, b := range blocks {
		if _, problems, err := tml.Check([]byte(b[1]), &tml.ValidateOptions{Limits: &lim}); err != nil || len(problems) > 0 {
			t.Errorf("block %d of the %s topic does not validate cleanly: %v %v", i+1, topic, err, problems)
		}
	}
}
