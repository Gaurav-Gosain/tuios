package agentproto

import (
	"crypto/rand"
	"strings"
	"unicode/utf8"
)

const answerMax = 256 << 10

// TurnRecord is one question of the conversation, as the pane that ran it
// recorded it. A turn_end carries the whole record, so the answer never has to
// be joined to its question later.
type TurnRecord struct {
	QueueDraft string `json:"queue_draft,omitempty"`
	// Key names the question, and Conversation the conversation it is in.
	Key          string `json:"key"`
	Conversation string `json:"conversation,omitempty"`
	// Controls lists the input markers this pane understands for this turn.
	Controls []string `json:"controls,omitempty"`
	// Question is the first line of the question.
	Question string `json:"question,omitempty"`
	// Stop is how the turn ended, one of the Stop words, empty on a prompt.
	// Detail is what the agent said about a turn that did not finish.
	Stop   string `json:"stop,omitempty"`
	Detail string `json:"detail,omitempty"`
	// Answer is the final message, empty when the turn has none. CutFront is
	// how many characters of a very long one are left out before it.
	Answer   string `json:"answer,omitempty"`
	CutFront int    `json:"cut_front,omitempty"`
}

type finalMessage struct {
	id       string
	text     strings.Builder
	cut      int
	cutBytes int
	progress bool
}

func (m *finalMessage) add(t Text) string {
	if t.clearsOther(m.id) {
		return ""
	}
	show := t.Text
	if t.Replace && t.MessageID == m.id && len(show) >= m.cutBytes {
		if rest, ok := strings.CutPrefix(show[m.cutBytes:], m.text.String()); ok {
			show = rest
		}
	}
	if t.Replace || t.MessageID != m.id {
		*m = finalMessage{id: t.MessageID}
	}
	m.progress = t.Progress
	m.text.WriteString(t.Text)
	if m.text.Len() > 2*answerMax {
		m.trim()
	}
	return show
}

func (m *finalMessage) trim() {
	s := m.text.String()
	i := len(s) - answerMax
	if i <= 0 {
		return
	}
	for i < len(s) && !utf8.RuneStart(s[i]) {
		i++
	}
	m.cut += utf8.RuneCountInString(s[:i])
	m.cutBytes += i
	m.text = strings.Builder{}
	m.text.WriteString(s[i:])
}

func (s *Session) beginRecord(text string) *TurnRecord {
	s.final = finalMessage{}
	s.turn = TurnRecord{Key: rand.Text(), Conversation: s.conversation, Question: RecordQuestion(text)}
	s.turn.Controls = []string{"stop-turn"}
	if _, ok := s.Agent.(turnSteerer); ok {
		s.turn.Controls = append(s.turn.Controls, "steer-agent")
	}
	open := s.turn
	return &open
}

func (s *Session) endRecord(res TurnResult) *TurnRecord {
	done := s.turn
	done.Stop = firstOf(res.Stop, StopFinished)
	if done.Stop != StopFinished {
		done.Detail = oneLine(res.Detail)
	} else if !s.final.progress {
		s.final.trim()
		done.Answer, done.CutFront = strings.TrimSpace(clean(s.final.text.String())), s.final.cut
	}
	return &done
}
