package transcriptview

import (
	"cmp"
	"slices"
	"strings"
)

// How the turn of a Question ended.
const (
	// EndAnswered is a turn with a final message.
	EndAnswered = "answered"
	// EndStopped is a turn that a person stopped.
	EndStopped = "stopped"
	// EndCompacted is a turn that a compaction of the conversation broke off.
	EndCompacted = "compacted"
	// EndFailed is a turn that ended on a failed request.
	EndFailed = "failed"
	// EndNoMessage is a turn that ended without a final message.
	EndNoMessage = "no-message"
)

const questionMax = 200

// Question is one question of a conversation and how its turn ended, as the
// record of the conversation says it. Nothing but the order of the record
// joins the two.
type Question struct {
	// Key is the id of the question in the record. Keys has every one when the
	// agent took several questions in one turn.
	Key  string
	Keys []string
	// Text is the first line of the question.
	Text string
	// AskedAt and EndedAt are in unix milliseconds, 0 when the record has none.
	AskedAt, EndedAt int64
	// End is how the turn ended, empty while it is open. Detail is what the
	// harness said about a turn that did not end with an answer.
	End    string
	Detail string
	// Answer is the final message. CutFront is how many characters of a very
	// long one are left out before it.
	Answer   string
	CutFront int

	worked, local, again, ended bool
	message, stage              string
	texts                       []string
}

// ReadQuestions reads the newest questions of the conversation at path, oldest
// first. It reads back until enough says that it has what the caller needs, or
// to the bound of one read, and then whole is false.
func ReadQuestions(path string, opts Options, enough func([]Question) bool) (questions []Question, whole bool, err error) {
	opts.After, opts.Before, opts.LongText, opts.marks = "", "", true, true
	opts.MaxBytes = scanMax
	opts.Enough = func(entries []Entry) bool { return enough(questionsOf(slices.Clone(entries))) }
	page, err := Read(path, opts)
	if err != nil {
		return nil, false, err
	}
	return questionsOf(page.Entries), page.Older == "", nil
}

func questionsOf(entries []Entry) []Question {
	var out []Question
	var cur *Question
	flush := func(end string) {
		if cur == nil {
			return
		}
		cur.settle(end)
		if cur.worked || cur.End == EndStopped || !cur.local && !cur.again {
			out = append(out, *cur)
		}
		cur = nil
	}
	for i := range entries {
		e := &entries[i]
		if e.Role == RoleUser && e.Kind == KindText {
			text, local, skip := questionLine(e.said())
			if skip {
				continue
			}
			key := cmp.Or(e.Key, e.ID)
			if cur != nil && !cur.worked && cur.End == "" && !cur.local && !cur.again {
				if !slices.Contains(cur.Keys, key) {
					cur.Keys = append(cur.Keys, key)
					cur.Text += " / " + text
				}
				continue
			}
			flush(EndNoMessage)
			cur = &Question{Key: key, Keys: []string{key}, Text: text, AskedAt: e.At, local: local}
			continue
		}
		if cur == nil {
			continue
		}
		if e.Kind == kindCompact {
			if cur.answered() || cur.End != "" || !cur.worked && cur.again {
				continue
			}
			next := &Question{Key: cmp.Or(e.Key, e.ID), Text: cur.Text, AskedAt: cur.AskedAt, again: true}
			next.Keys = []string{next.Key}
			cur.EndedAt = e.At
			flush(EndCompacted)
			cur = next
			continue
		}
		cur.take(e)
	}
	flush("")
	return out
}

func (e *Entry) said() string {
	if e.raw != nil {
		return e.raw.text
	}
	return e.Text
}

func questionLine(s string) (line string, local, skip bool) {
	s = strings.TrimSpace(s)
	for _, tag := range []string{"<local-command-", "<bash-stdout>", "<bash-stderr>", "<bash-input>"} {
		if strings.HasPrefix(s, tag) {
			return "", false, true
		}
	}
	if _, name, ok := strings.Cut(s, "<command-name>"); ok && strings.HasPrefix(s, "<command-") {
		name, _, _ = strings.Cut(name, "</command-name>")
		_, args, _ := strings.Cut(s, "<command-args>")
		args, _, _ = strings.Cut(args, "</command-args>")
		s, local = strings.TrimSpace(name+" "+args), true
	}
	line = oneLine(s)
	if head := []rune(line); len(head) > questionMax {
		line = string(head[:questionMax]) + "..."
	}
	return line, local, false
}

func (q *Question) take(e *Entry) {
	switch e.Kind {
	case KindInterrupt:
		if !q.answered() {
			q.End, q.Detail, q.EndedAt = EndStopped, e.Text, e.At
		}
		return
	case kindTurnEnd:
		q.ended, q.EndedAt = true, cmp.Or(e.At, q.EndedAt)
		return
	case KindToolCall, KindTodos, KindPlan, KindError:
		q.work()
		if e.Kind == KindError {
			q.stage, q.Detail = StageFailed, e.said()
		}
	case KindText:
		if e.Role != RoleAssistant || strings.TrimSpace(e.said()) == "" {
			return
		}
		if e.Stage == StageProgress || e.Stage == StageFailed || e.Message != q.message {
			q.work()
		}
		q.worked, q.stage, q.message = true, e.Stage, e.Message
		switch e.Stage {
		case StageFailed:
			q.Detail = e.said()
		case StageProgress:
		default:
			q.texts = append(q.texts, strings.TrimSpace(e.said()))
			q.CutFront += e.CutFront
		}
	default:
		return
	}
	q.EndedAt = cmp.Or(e.At, q.EndedAt)
}

func (q *Question) work() {
	q.worked, q.ended, q.End, q.Detail = true, false, "", ""
	q.texts, q.CutFront, q.message, q.stage = nil, 0, "", ""
}

func (q *Question) answered() bool {
	return len(q.texts) > 0 && (q.stage == StageFinal || q.ended)
}

func (q *Question) settle(end string) {
	switch {
	case q.End != "":
	case q.answered(), len(q.texts) > 0 && end == EndNoMessage:
		q.End, q.Answer = EndAnswered, strings.Join(q.texts, "\n\n")
	case q.stage == StageFailed && (end != "" || q.ended):
		q.End = EndFailed
	case end == "" && q.ended:
		q.End = EndNoMessage
	default:
		q.End = end
	}
	if q.End != EndAnswered {
		q.CutFront = 0
	}
}
