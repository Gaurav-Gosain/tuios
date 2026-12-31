package app

import "testing"

func TestMailNarrowCopyKeepsWholeGraphemes(t *testing.T) {
	line := "界🙂"
	spans, _ := agentMailWrapLine(line, 1)
	v := agentMailView{lines: [][]string{{line}}}
	for _, s := range spans {
		v.rows = append(v.rows, agentMailRow{a: s[0], b: s[1]})
	}
	if got := v.selText(agentMailSel{on: true}); got != "界" || len(spans) != 2 {
		t.Fatalf("first selection %q, spans %v", got, spans)
	}
}
