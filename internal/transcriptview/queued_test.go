package transcriptview

import (
	"slices"
	"strings"
	"testing"
)

func TestQueuedPromptNeedsTheStartOfTheTurn(t *testing.T) {
	queued := rec{"type": "attachment", "uuid": "b", "attachment": rec{"type": "queued_command", "prompt": "Second"}}
	tail := []rec{ccTool("1"), queued, ccSays("2", "end_turn", "Both"), ccMeta("h", "go on"), ccSays("3", "end_turn", "Later")}
	padding := rec{"type": "progress", "data": strings.Repeat("x", scanFirst)}
	for _, key := range []string{"", "b", "h"} {
		path := recordFile(t, append([]rec{ccUser("a", "First"), padding}, tail...)...)
		qs, _, err := ReadQuestions(path, Options{Format: FormatClaude}, func(qs []Question) bool {
			return slices.ContainsFunc(qs, func(q Question) bool {
				return q.End == EndAnswered && (key == "" || slices.Contains(q.Keys, key))
			})
		})
		if err != nil || len(qs) != 2 || qs[0].Key != "a" || !slices.Contains(qs[0].Keys, "b") || qs[0].Text != "First / Second" || qs[1].Text != qs[0].Text || qs[1].Unsure {
			t.Errorf("key %q gives %+v, %v", key, qs, err)
		}
	}
	qs, _, err := ReadQuestions(recordFile(t, tail...), Options{Format: FormatClaude}, all)
	if err != nil || len(qs) != 2 || !qs[0].Unsure || !qs[1].Unsure {
		t.Errorf("missing start gives %+v, %v", qs, err)
	}
}
