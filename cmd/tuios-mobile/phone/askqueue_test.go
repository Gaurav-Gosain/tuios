package phone

import (
	"testing"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func queued(id string, since int64) Row {
	return Row{Machine: "devbox", Item: &dc.AttentionItem{ID: id, Session: "s", Window: "w" + id, Kind: dc.AttentionApproval, RequestID: "r" + id, Summary: "approve Bash: " + id, Since: since}}
}

type queueRig struct {
	t *testing.T
	q AskQueue
}

func (r *queueRig) want(what, id string, full bool, more int, at AskPlace, rows ...Row) {
	r.t.Helper()
	got, ok := r.q.Next(rows, at)
	if id == "" {
		if ok {
			r.t.Fatalf("%s: shows %s", what, got.Row.Item.ID)
		}
		return
	}
	if !ok || got.Row.Item.ID != id || got.Full != full || got.More != more {
		r.t.Fatalf("%s: shown %v, %+v, item %+v", what, ok, got, got.Row.Item)
	}
}

func atPane(id string) AskPlace { return AskPlace{Here: AgentKey{"devbox", "s", "w" + id}} }

// TestAQuestionKeepsItsPlace: a question that shows stays, also when an older
// one or one more arrives.
func TestAQuestionKeepsItsPlace(t *testing.T) {
	r := &queueRig{t: t}
	a, b, c := queued("a", 5), queued("b", 9), queued("c", 1)
	r.want("the pane in view", "b", true, 1, atPane("b"), a, b)
	r.want("an older one arrives", "b", true, 2, atPane("b"), c, a, b)
	r.want("the person goes to another pane", "b", true, 2, atPane("a"), c, a, b)
	r.want("it closes on another device", "a", true, 1, atPane("a"), c, a)
	r.want("all close", "", false, 0, atPane("a"))
}

// TestAnotherAgentAsksInOneLine: a question of an agent that is not on the
// screen is one line, and the oldest comes first. A touch opens it.
func TestAnotherAgentAsksInOneLine(t *testing.T) {
	r := &queueRig{t: t}
	a, b := queued("a", 5), queued("b", 9)
	r.want("no pane", "a", false, 1, AskPlace{}, b, a)
	r.want("another pane", "a", false, 1, atPane("z"), b, a)
	r.want("the pane of b", "b", true, 1, atPane("b"), b, a)
	r.q = AskQueue{}
	r.want("one line", "a", false, 1, AskPlace{}, b, a)
	r.q.Open(a)
	r.want("a touch", "a", true, 1, atPane("b"), b, a)
}

// TestTheNextQuestionFollows: after an answer the next question is full, and
// the answered one does not come back while the machine still lists it.
func TestTheNextQuestionFollows(t *testing.T) {
	r := &queueRig{t: t}
	a, b := queued("a", 5), queued("b", 9)
	r.want("first", "a", true, 1, atPane("a"), a, b)
	r.q.Answered(a)
	r.want("the next", "b", true, 0, atPane("a"), a, b)
	r.want("it stays full", "b", true, 0, atPane("a"), a, b)
	r.q.Failed(a)
	r.want("the answer failed", "a", true, 1, atPane("a"), a, b)
	r.q.Answered(a)
	again := queued("a", 20)
	again.Item.RequestID, again.Item.Summary = "r2", "approve Bash: more"
	r.want("the same agent asks again", "a", true, 1, atPane("a"), again, b)
}

// TestTheRunOfAnswersEnds: a question that comes long after the last answer is
// one line again.
func TestTheRunOfAnswersEnds(t *testing.T) {
	r := &queueRig{t: t}
	a, b := queued("a", 5), queued("b", 9)
	r.want("first", "a", true, 0, atPane("a"), a)
	r.q.Answered(a)
	r.want("no more", "", false, 0, atPane("a"), a)
	r.want("a new one", "b", false, 0, atPane("a"), b)
}

// TestLaterPutsAQuestionOff: a question that the person puts off stays away
// until the app comes back. The next one does not jump up in its place.
func TestLaterPutsAQuestionOff(t *testing.T) {
	r := &queueRig{t: t}
	a, b := queued("a", 5), queued("b", 9)
	r.want("first", "a", true, 1, atPane("a"), a, b)
	r.q.Later(a)
	r.want("the other", "b", false, 0, atPane("a"), a, b)
	r.q.Later(b)
	r.want("none", "", false, 0, atPane("a"), a, b)
	r.q.Visit()
	r.want("the app comes back", "a", true, 1, atPane("a"), a, b)
}

// TestTypingKeepsTheLine: a question does not take the place of the text while
// the person writes.
func TestTypingKeepsTheLine(t *testing.T) {
	r := &queueRig{t: t}
	a := queued("a", 5)
	at := atPane("a")
	at.Typing = true
	r.want("while the person writes", "a", false, 0, at, a)
	r.want("after it", "a", true, 0, atPane("a"), a)
}

// TestTheQueueTakesOnlyQuestions: a finished agent, a snoozed question and mail
// do not show over a pane.
func TestTheQueueTakesOnlyQuestions(t *testing.T) {
	r := &queueRig{t: t}
	done, off, mail := queued("a", 1), queued("b", 2), queued("c", 3)
	done.Item.Kind, done.Item.RequestID = dc.AttentionFinished, ""
	off.Item.SnoozedUntil = 99
	mail.Item.Kind, mail.Item.RequestID = dc.AttentionMail, ""
	r.want("none of them", "", false, 0, atPane("a"), done, off, mail, Row{Machine: "devbox"})
}
