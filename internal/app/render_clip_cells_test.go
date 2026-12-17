package app

import "testing"

func TestSkipCellsDropsASequenceThatTheSkippedRuneCancelled(t *testing.T) {
	for _, c := range []struct {
		line string
		n    int
		want string
	}{
		{"0\x1b\u04670", 2, "0\x1b[0m"},
		{"0\x1b[3\u04671m", 2, "1m\x1b[0m"},
		{"0\x9b3\u04671m", 2, "1m\x1b[0m"},
		{"0\x1b(\u04671", 2, "1\x1b[0m"},
		{"0\x1b]8;;x\x1b\u04671", 2, "1\x1b[0m"},
		{"0\x1b\u04670", 1, "\x1b\u04670\x1b[0m"},
		{"\x1b[31mab", 1, "\x1b[31mb\x1b[0m"},
		{"a\x1b[1mb", 1, "\x1b[1mb\x1b[0m"},
		{"\x1b]8;;x\aab", 1, "\x1b]8;;x\ab\x1b[0m"},
	} {
		if got := skipCells(c.line, c.n); got != c.want {
			t.Errorf("skipCells(%q, %d) = %q, want %q", c.line, c.n, got, c.want)
		}
	}
}

func TestClipWindowContentFormsNoSequenceAtTheCut(t *testing.T) {
	for _, c := range []struct {
		line string
		x    int
		want string
	}{
		{"ab\x1b\u04670def", 0, "ab\x1b[0m"},
		{"zab\x1b[3\u04671mdef", -1, "ab\x1b[0m"},
	} {
		if got, _, _ := clipWindowContent(c.line, c.x, 0, 2, 24); got != c.want {
			t.Errorf("clipWindowContent(%q, %d, 0, 2, 24) = %q, want %q", c.line, c.x, got, c.want)
		}
	}
}
