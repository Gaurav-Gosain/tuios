package session

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestAgentNameInPromptsAndMail(t *testing.T) {
	name := "a\u202e\u200b\u2066\x1b\x00\n\u0080“”„‟«»‹›‘’\"'\x60「」❝❞b"
	w := WindowState{CustomName: name}
	if got := reviewAgentName(&w); got != "ab" {
		t.Fatalf("review name %q", got)
	}
	if got := windowNameOrID(w); got != "ab" {
		t.Fatalf("lead name %q", got)
	}
	if got := personPresses(windowNameOrID(w), w, childPrompt{}); !strings.Contains(got, "“ab”") {
		t.Error(got)
	}
	if got := agentsEndedWords([]agentEnd{{name: name}}, memoryRead{}); !strings.Contains(got, "“ab”") {
		t.Error(got)
	}
	if got := MailSender("12345678", name); !strings.Contains(got, `"ab"`) {
		t.Error(got)
	}
	if got := AgentName(strings.Repeat("界", 200), 17); ansi.StringWidth(got) > 17 || !strings.HasSuffix(got, "…") {
		t.Errorf("wide name %q", got)
	}
}
