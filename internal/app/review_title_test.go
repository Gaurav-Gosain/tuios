package app

import (
	"strings"
	"testing"
)

func TestReviewShortTitle(t *testing.T) {
	m, f := reviewOS(t)
	f.diff["session"] = "notes-agent-update-guide"
	openReviewed(t, m)
	m.Width, m.Height = 80, 24
	m.review.who = "update-guide"
	title := reviewFrameText(t, m)[1]
	if !strings.Contains(title, "0 notes") || !strings.Contains(title, "notes-agent-update-guide") {
		t.Errorf("short title %q", title)
	}
	m.review.who = "UI"
	if title := reviewFrameText(t, m)[1]; !strings.Contains(title, "  UI  ") {
		t.Errorf("missing pane %q", title)
	}
}
