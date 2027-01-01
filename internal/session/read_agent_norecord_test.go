package session

import (
	"strings"
	"testing"
	"time"
)

// TestAWaitEndsWhenNoConversationCanShowThePrompt: an agent took a prompt, and
// tuios has no conversation that could show it. The wait for the prompt ends
// at once for an agent that tuios cannot read, and after a short time for one
// whose hooks say nothing. With a conversation, or when the caller wants the
// answer, the record still gets its full time.
func TestAWaitEndsWhenNoConversationCanShowThePrompt(t *testing.T) {
	for _, tc := range []struct {
		name, harness, wait string
		record              bool
		ends                time.Duration
	}{
		{"an agent that tuios cannot read", "opencode", waitForTaken, false, 0},
		{"an agent without hooks", "claude-code", waitForTaken, false, answerNoRecordLag},
		{"a conversation without the text yet", "claude-code", waitForTaken, true, answerRecordLag},
		{"a wait for the answer", "opencode", waitForAnswer, false, answerRecordLag},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, _, sess, _, _, w := queueFixture(t)
			reportAs(t, sess, w, AgentStateIdle, tc.harness)
			if tc.record {
				joinRecord(t, sess, w, tc.harness, "claude-code-jsonl", convA, ccRecord(t, "prior", "another text", "prior"))
			}
			id := d.notePrompt(sess, w, "count the files")
			d.queue.sent.took(id)
			ended := func(age time.Duration) bool {
				t.Helper()
				d.queue.sent.update(id, func(p *sentPrompt) { p.At = time.Now().Add(-age).UnixNano() })
				out := d.promptAnswer(sess, id, tc.wait)
				p := out.Prompt
				if p.Final != (p.Status == PromptAnswerUnclear) || p.Proof != PromptProofState {
					t.Fatalf("after %v the prompt is %+v", age, p)
				}
				if p.Final && !tc.record && !strings.Contains(out.Note, "cannot read its conversation") {
					t.Errorf("the note is %q", out.Note)
				}
				return p.Final
			}
			if !ended(tc.ends + 10*time.Millisecond) {
				t.Errorf("the wait does not end after %v", tc.ends)
			}
			if tc.ends > 0 && ended(tc.ends/2) {
				t.Errorf("the wait ends before %v", tc.ends)
			}
		})
	}
}
