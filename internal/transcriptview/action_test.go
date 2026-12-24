package transcriptview

import "testing"

func TestStepAction(t *testing.T) {
	for _, tc := range []struct {
		entry Entry
		want  Action
	}{
		{Entry{Kind: KindText, Image: &Image{MediaType: "image/png"}}, ActionPicture},
		{Entry{Kind: KindToolCall, Tool: "Bash", Calls: AgentCallsOf("Bash", "tuios send-agent-message -w docs hello", nil)}, ActionMail},
		{Entry{Tool: "Bash", Calls: []AgentCall{{Verb: CallRead}}}, ActionMail},
		{Entry{Tool: "Bash", Calls: []AgentCall{{Verb: CallAskHuman}}}, ActionQuestion},
		{Entry{Tool: "Bash", Calls: []AgentCall{{Verb: CallStart}}}, ActionHelper},
		{Entry{Tool: "request_user_input_async"}, ActionQuestion},
		{Entry{Kind: KindLimit}, ActionLimit},
		{Entry{Kind: KindCompact}, ActionSummary},
		{Entry{Kind: KindError}, ActionError},
		{Entry{Kind: KindTodos}, ActionTodos},
		{Entry{Kind: KindThinking}, ActionThinking},
		{Entry{Kind: KindPlan}, ActionPlan},
		{Entry{Tool: "Write", Created: true}, ActionCreate},
		{Entry{Tool: "Bash", Target: "echo mail"}, ActionCommand},
		{Entry{Tool: "Read"}, ActionRead},
	} {
		if got := StepAction(&tc.entry); got != tc.want {
			t.Errorf("%+v: got %d, want %d", tc.entry, got, tc.want)
		}
	}
}
