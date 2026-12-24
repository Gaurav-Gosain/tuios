package session

import (
	"testing"
)

// TestALeadDoesNotAnswerAPromptItCannotSeeWhole: the dialog is taller than the
// pane, so its command is cut. peek-prompt says so. A lead that may answer
// tool calls is refused, also when it denies, and the person still answers.
//
// Negative control: with the Whole check removed from verbRespond, the lead
// approves a command that nobody saw.
func TestALeadDoesNotAnswerAPromptItCannotSeeWhole(t *testing.T) {
	f := newLeadFixture(t, "claude-code", "cut")
	f.let("tools")
	pk := result(t, f.person("peek-prompt", map[string]any{"session": "crew", "window": f.window}))
	if pk["partial"] != true || pk["answerable"] != true {
		t.Fatalf("peek: partial %v, answerable %v", pk["partial"], pk["answerable"])
	}
	id := f.promptID()
	for _, action := range []string{"approve", "deny"} {
		f.refused(action, f.answer(f.lead, action, id), ErrVerbForbidden, "cannot see all of the prompt")
	}
	tui := attachTUI(t, f.sp, "crew")
	result(t, f.person("respond", map[string]any{"session": "crew", "window": f.window, "action": "approve", "prompt_id": id, "human_nonce": tui.HumanNonce()}))
	if got := f.received(); got != "1" {
		t.Errorf("the child read %q, want 1", got)
	}
}

// TestALeadAnswersAWholePrompt: the same setting on a dialog that the reader
// sees from its top to its choices.
func TestALeadAnswersAWholePrompt(t *testing.T) {
	f := newLeadFixture(t, "claude-code", "tool")
	f.let("tools")
	if pk := result(t, f.person("peek-prompt", map[string]any{"session": "crew", "window": f.window})); pk["partial"] != false {
		t.Fatalf("peek: partial %v", pk["partial"])
	}
	result(t, f.answer(f.lead, "approve", f.promptID()))
	if got := f.received(); got != "1" {
		t.Errorf("the child read %q, want 1", got)
	}
}
