package session

import (
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/invisible"
	"github.com/Gaurav-Gosain/tuios/internal/lazyre"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

const (
	sentPromptsKept = 256
	promptTagLen    = 6
	sentWordsMax    = 16 << 10
	planModeMark    = "/plan "
)

type sentPrompt struct {
	ID      string `json:"id"`
	Window  string `json:"window"`
	Session string `json:"session"`
	Words   string `json:"words,omitempty"`
	First   string `json:"first,omitempty"`
	Cut     bool   `json:"cut,omitempty"`
	At      int64  `json:"at,omitempty"`
	Took    bool   `json:"took,omitempty"`
	Stalled bool   `json:"stalled,omitempty"`
	Dropped string `json:"dropped,omitempty"`
}

type sentPrompts struct {
	mu   sync.Mutex
	list []*sentPrompt
}

var pasteMark = lazyre.New(`<[/\\]{0,2}pasted_content[^<>]*>`)

func promptWords(text string) string {
	return strings.Join(strings.Fields(pasteMark().ReplaceAllString(transcriptText(text), " ")), " ")
}

func (s *sentPrompts) add(p sentPrompt) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.list = append(s.list, &p)
	if over := len(s.list) - sentPromptsKept; over > 0 {
		s.list = slices.Delete(s.list, 0, over)
	}
}

func (s *sentPrompts) update(id string, f func(*sentPrompt)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := s.indexLocked(id); i >= 0 {
		f(s.list[i])
	}
}

func (s *sentPrompts) indexLocked(id string) int {
	return slices.IndexFunc(s.list, func(p *sentPrompt) bool { return p.ID == id })
}

func (s *sentPrompts) typing(id, text string, at time.Time) {
	text, _ = invisible.StripHidden(text)
	text = promptBody(text)
	first, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	words, first := promptWords(text), promptWords(first)
	cut := len(words) > sentWordsMax
	if cut {
		words = words[:sentWordsMax]
	}
	first = first[:min(len(first), sentWordsMax)]
	s.update(id, func(p *sentPrompt) { p.Words, p.First, p.Cut, p.At = words, first, cut, at.UnixNano() })
}

func (s *sentPrompts) untyped(id string) {
	s.update(id, func(p *sentPrompt) { p.At = 0 })
}

func (s *sentPrompts) took(id string) {
	s.update(id, func(p *sentPrompt) { p.Took, p.Stalled = true, false })
}

func (s *sentPrompts) stalled(id string) {
	s.update(id, func(p *sentPrompt) { p.Stalled = !p.Took })
}

func (s *sentPrompts) dropped(id, why string) {
	s.update(id, func(p *sentPrompt) { p.Dropped = why })
}

func (s *sentPrompts) forget(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := s.indexLocked(id); i >= 0 {
		s.list = slices.Delete(s.list, i, i+1)
	}
}

func (s *sentPrompts) get(id string) (sentPrompt, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := s.indexLocked(id); i >= 0 {
		return *s.list[i], true
	}
	return sentPrompt{}, false
}

func (s *sentPrompts) typedInto(window string) []sentPrompt {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []sentPrompt
	for _, p := range s.list {
		if p.Window == window && p.At > 0 {
			out = append(out, *p)
		}
	}
	sortx.SortStableFunc(out, func(a, b sentPrompt) int { return int(max(min(a.At-b.At, 1), -1)) })
	return out
}

func (s *sentPrompts) snapshot() []sentPrompt {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]sentPrompt, len(s.list))
	for i, p := range s.list {
		out[i] = *p
	}
	return out
}

func (d *Daemon) promptIDLocked() string {
	d.queue.seq++
	tag := d.events.bootIdentity()
	return "q" + strconv.FormatUint(d.queue.seq, 10) + "-" + tag[:min(len(tag), promptTagLen)]
}

func (d *Daemon) notePrompt(sess *Session, window, text string) string {
	d.queue.mu.Lock()
	id := d.promptIDLocked()
	d.queue.mu.Unlock()
	d.queue.sent.add(sentPrompt{ID: id, Window: window, Session: sess.ID})
	d.queue.sent.typing(id, text, time.Now())
	return id
}

func (g *promptGate) proves() bool { return g.startState != AgentStateWorking }

func (d *Daemon) watchNotedPrompt(sess *Session, pty *PTY, gate *promptGate, id string) {
	if !gate.proves() {
		return
	}
	d.goTracked(func() {
		switch taken, gone := d.waitPromptTaken(sess, pty, gate, d.promptStall()); {
		case taken:
			d.queue.sent.took(id)
		case !gone && d.ctx.Err() == nil:
			d.queue.sent.stalled(id)
		}
	})
}

func (p *sentPrompt) floor() int64 {
	return time.Unix(0, p.At).Truncate(time.Second).UnixMilli()
}

func (p *sentPrompt) asked(a transcriptview.Ask, firstOnly bool) bool {
	got := promptWords(a.Text)
	switch {
	case got == "" || a.At < p.floor():
		return false
	case firstOnly:
		return strings.HasPrefix(p.First, strings.TrimSuffix(got, "..."))
	}
	for _, got := range []string{got, strings.TrimPrefix(got, planModeMark)} {
		if got == p.Words || p.Cut && strings.HasPrefix(got, p.Words) || a.Cut && strings.HasPrefix(p.Words, got) {
			return true
		}
	}
	return false
}

func answeringTurn(sent []sentPrompt, id string, turns []ReadAgentTurn, firstOnly bool) int {
	turnOf := make(map[int]int)
	for t := range turns {
		for _, a := range turns[t].asks {
			for i := len(sent) - 1; i >= 0; i-- {
				if _, has := turnOf[i]; !has && sent[i].asked(a, firstOnly) {
					turnOf[i] = t
					break
				}
			}
		}
	}
	for i := range sent {
		for j := i + 1; j < len(sent); j++ {
			a, hasA := turnOf[i]
			b, hasB := turnOf[j]
			if hasA && hasB && a > b && sent[i].Words == sent[j].Words {
				turnOf[i], turnOf[j] = b, a
			}
		}
	}
	for i, t := range turnOf {
		if sent[i].ID == id {
			return t
		}
	}
	return -1
}
