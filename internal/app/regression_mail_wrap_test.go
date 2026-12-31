package app

import "testing"

func TestMailWrapKeepsWideCharacterWhole(t *testing.T) {
	const line = "界x"
	spans, _ := agentMailWrapLine(line, 1)
	if len(spans) != 2 || spans[0] != [2]int{0, len("界")} || spans[1] != [2]int{len("界"), len(line)} {
		t.Fatalf("The first row must contain the whole character. Got %v.", spans)
	}
}
