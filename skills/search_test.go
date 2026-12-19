package skills

import (
	"strings"
	"testing"
)

func TestSearchFindsTheSection(t *testing.T) {
	for _, tc := range []struct{ query, topic, inText string }{
		{"how do I send mail to another agent", "mail", "send-agent-message"},
		{"tmux shim", "tmux", "tmux"},
		{"checkpoint", "checkpoints", "checkpoint"},
	} {
		got := Search(tc.query, 3)
		if len(got) == 0 {
			t.Errorf("Search(%q) found nothing", tc.query)
			continue
		}
		ok := false
		for _, s := range got {
			if s.Topic == tc.topic && strings.Contains(s.Text, tc.inText) {
				ok = true
			}
		}
		if !ok {
			var where []string
			for _, s := range got {
				where = append(where, s.Topic+": "+s.Heading)
			}
			t.Errorf("Search(%q) = %v, want a section of %s", tc.query, where, tc.topic)
		}
	}
}

func TestSearchIgnoresEmptyQuestions(t *testing.T) {
	for _, q := range []string{"", "how do I", "  ?  "} {
		if got := Search(q, 5); len(got) != 0 {
			t.Errorf("Search(%q) = %d sections, want none", q, len(got))
		}
	}
}

func TestSectionsKeepFencesWhole(t *testing.T) {
	got := splitSections("x", "# T\nintro\nline\n## A\ntext\n```\n## not a heading\n```\n")
	if len(got) != 2 || got[1].Heading != "A" || !strings.Contains(got[1].Text, "## not a heading") {
		t.Fatalf("splitSections = %+v", got)
	}
}
