package agentproto

import (
	"io"
	"strings"
	"testing"
)

// TestATurnRecordHoldsQuestionAndAnswer: the end of a turn carries its question
// and only the final message. Commentary, a withdrawn message and text before a
// tool call are not the answer, and a turn that a person stopped has none.
//
// Negative control: without the reset at a tool call, "Checking." is an answer.
func TestATurnRecordHoldsQuestionAndAnswer(t *testing.T) {
	run := Tool{ID: "c1", Kind: "execute", Status: ToolRunning, Input: map[string]string{"command": "make"}}
	done := run
	done.Status = ToolDone
	long := strings.Repeat("a", 100_000) + "END"
	for name, c := range map[string]struct {
		events []Event
		stop   string
		want   string
	}{
		"a tool between":    {[]Event{Text{Text: "Checking.", MessageID: "m1"}, run, done, Text{Text: "Done.\n", MessageID: "m2"}, Text{Text: "Result.", MessageID: "m2"}}, StopFinished, "Done.\nResult."},
		"only progress":     {[]Event{Text{Text: "Checking."}, run, done}, StopFinished, ""},
		"commentary last":   {[]Event{Text{Text: "Checking.", MessageID: "m1"}, Text{MessageID: "m1", Progress: true}}, StopFinished, ""},
		"withdraw earlier":  {[]Event{Text{Text: "Draft.", MessageID: "m1"}, Text{Text: "Answer.", MessageID: "m2"}, Text{MessageID: "m1", Replace: true}}, StopFinished, "Answer."},
		"a withdrawn one":   {[]Event{Text{Text: "Wrong.", MessageID: "m1"}, Text{MessageID: "m1", Replace: true}}, StopFinished, ""},
		"a long one":        {[]Event{Text{Text: long, MessageID: "m1"}}, StopFinished, long},
		"a person stops it": {[]Event{Text{Text: "Partial.", MessageID: "m1"}}, StopCancelled, ""},
	} {
		t.Run(name, func(t *testing.T) {
			f := startFeedSession(t, "")
			if _, err := io.WriteString(f.keys, "first line\r"); err != nil {
				t.Fatal(err)
			}
			<-f.agent.prompts
			f.rep.next(t)
			asked := f.rep.nextActivity(t).Turn
			for _, e := range c.events {
				f.s.Emit(e)
			}
			f.agent.ends <- TurnResult{Stop: c.stop}
			var end Activity
			for end.Event != ActivityTurnEnd {
				end = f.rep.nextActivity(t)
			}
			got := end.Turn
			if asked == nil || got == nil || asked.Key == "" || got.Key != asked.Key || got.Question != "first line" || got.Stop != c.stop || got.Answer != c.want {
				t.Errorf("asked %+v, ended %+v", asked, got)
			}
		})
	}
}
