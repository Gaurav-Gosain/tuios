package session

import (
	"crypto/sha256"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/agentproto"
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

type promptPosition struct {
	Staged   bool   `json:"staged,omitempty"`
	Ticket   string `json:"ticket,omitempty"`
	PID      int    `json:"pid,omitempty"`
	Thread   string `json:"thread,omitempty"`
	Path     string `json:"path,omitempty"`
	Offset   int64  `json:"offset,omitempty"`
	After    string `json:"after,omitempty"`
	Protocol bool   `json:"protocol,omitempty"`
}

type sentPrompt struct {
	Expired  bool              `json:"expired,omitempty"`
	Pinned   bool              `json:"pinned,omitempty"`
	Digest   [sha256.Size]byte `json:"digest,omitzero"`
	Position promptPosition    `json:"position,omitzero"`
	ID       string            `json:"id"`
	Window   string            `json:"window"`
	Session  string            `json:"session"`
	Words    string            `json:"words,omitempty"`
	First    string            `json:"first,omitempty"`
	Cut      bool              `json:"cut,omitempty"`
	At       int64             `json:"at,omitempty"`
	Took     bool              `json:"took,omitempty"`
	Stalled  bool              `json:"stalled,omitempty"`
	Dropped  string            `json:"dropped,omitempty"`
}

type sentPrompts struct {
	mu   sync.Mutex
	list []*sentPrompt
}

var pasteMark = lazyre.New(`<[/\\]{0,2}pasted_content[^<>]*>`)

func promptWords(text string) string {
	return strings.Join(strings.Fields(pasteMark().ReplaceAllString(transcriptText(text), " ")), " ")
}

func promptNumber(id string) uint64 {
	n, _, _ := strings.Cut(strings.TrimPrefix(id, "q"), "-")
	seq, _ := strconv.ParseUint(n, 10, 64)
	return seq
}

func (s *sentPrompts) add(p sentPrompt) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := len(s.list)
	n := promptNumber(p.ID)
	for i > 0 && n != 0 && !s.list[i-1].Expired && promptNumber(s.list[i-1].ID) > n {
		i--
	}
	s.list = sortx.Insert(s.list, i, &p)
	oldest := len(s.list) - sentPromptsKept - 1
	if oldest < 0 || s.list[oldest].Expired {
		return
	}
	if old := s.list[oldest]; old.Pinned {
		old.Expired = true
		old.Words = ""
		if !old.Position.legacy() {
			old.First = ""
		}
	} else {
		s.list = slices.Delete(s.list, oldest, oldest+1)
	}
}

func (s *sentPrompts) pin(p sentPrompt) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := s.indexLocked(p.ID); i >= 0 {
		s.list[i].Pinned = true
		return
	}
	p.Pinned, p.Expired = true, true
	s.list = sortx.Insert(s.list, 0, &p)
}

func (s *sentPrompts) update(id string, f func(*sentPrompt)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := s.indexLocked(id); i >= 0 {
		p := s.list[i]
		f(p)
		if p.Expired && !p.Pinned {
			s.list = slices.Delete(s.list, i, i+1)
		}
	}
}

func (s *sentPrompts) indexLocked(id string) int {
	for i, p := range s.list {
		if p.ID == id {
			return i
		}
	}
	return -1
}

func (d *Daemon) markPrompt(sess *Session, window, id, text string) (file os.FileInfo) {
	var pos promptPosition
	if d.paneProtocol(window) != "" {
		pos.Protocol = true
		if turns, _ := d.protoTurns.read(window); len(turns) != 0 {
			pos.After = turns[len(turns)-1].Key
		}
	} else if f, ok := sess.joinedConversation(window); ok {
		if info, err := os.Lstat(f.path); err == nil && info.Mode().IsRegular() {
			pos.Path, pos.Offset = f.path, info.Size()
			file = info
		}
	}
	d.queue.sent.typingAt(id, text, time.Now(), pos)
	return file
}

func (s *sentPrompts) typingAt(id, text string, at time.Time, pos promptPosition) {
	text, _ = invisible.StripHidden(text)
	text = promptBody(text)
	first, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	if pos.Protocol {
		first = agentproto.RecordQuestion(text)
	}
	words, first := promptWords(text), promptWords(first)
	cut := len(words) > sentWordsMax
	var digest [sha256.Size]byte
	if cut {
		digest = sha256.Sum256([]byte(words))
		words = strings.Clone(cutUTF8(words, sentWordsMax))
	}
	first = cutUTF8(first, sentWordsMax)
	s.update(id, func(p *sentPrompt) {
		if !p.Expired {
			p.Words, p.First, p.Cut, p.Digest = words, first, cut, digest
		} else if pos.legacy() {
			p.First = first
		}
		p.At, p.Position, p.Pinned = at.UnixNano(), pos, pos.Ticket != "" || pos.legacy()
	})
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

func (s *sentPrompts) byTicket(ticket string) (sentPrompt, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.list {
		if p.Position.Ticket == ticket {
			return *p, true
		}
	}
	return sentPrompt{}, false
}

func (s *sentPrompts) typedInto(window string) []sentPrompt {
	return s.typedFor(window, "")
}

func (s *sentPrompts) typedFor(window, legacyID string) []sentPrompt {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []sentPrompt
	for _, p := range s.list {
		private := legacyID != "" && p.ID == legacyID && p.Pinned && p.Position.legacy()
		if (!p.Expired || private) && p.Window == window && p.At > 0 {
			out = append(out, *p)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At < out[j].At })
	return out
}

func (s *sentPrompts) snapshot() []sentPrompt {
	in := s.handoff()
	out := in[:0]
	for _, p := range in {
		if !p.Expired {
			out = append(out, p)
		}
	}
	clear(in[len(out):])
	return out
}

func (s *sentPrompts) handoff() []sentPrompt {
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
	d.markPrompt(sess, window, id, text)
	return id
}

func (g *promptGate) proves() bool { return g.startState != AgentStateWorking }

func (d *Daemon) watchNotedPrompt(sess *Session, pty *PTY, gate *promptGate, id string) {
	if !gate.proves() {
		return
	}
	d.goTracked(func() { d.waitNotedPrompt(sess, pty, gate, id) })
}

func (d *Daemon) waitNotedPrompt(sess *Session, pty *PTY, gate *promptGate, id string) (taken, gone bool) {
	taken, gone = d.waitPromptTaken(sess, pty, gate, d.promptStall())
	switch {
	case taken:
		d.queue.sent.took(id)
	case !gone && d.ctx.Err() == nil:
		d.queue.sent.stalled(id)
	}
	return taken, gone
}

func (d *Daemon) confirmPrompt(sess *Session, proof mailProof, gate *promptGate, id string) *verbError {
	pty := proof.pty
	taken, gone := d.waitNotedPrompt(sess, pty, gate, id)
	if taken {
		if gate.taken == "screen" {
			sess.scanPaneForAgent(pty.ID, gate.reg)
		}
		return nil
	}
	if gone || pty.IsExited() {
		return newVerbError(ErrVerbPromptStalled, "The pane closed before tuios could confirm delivery. Check the agent before you send the prompt again.")
	}
	box := d.inspectPromptBox(sess, gate.windowID, proof, false)
	if box.literal != "" && pty.humanKeyAt.Load() == proof.keyAt {
		hint := strings.Clone(box.literal)
		pty.stalledHint.Store(&hint)
	}
	return verbErrCmdVerb(ErrVerbPromptStalled, "tuios sent Enter but could not confirm that the agent took prompt "+id+". "+box.state(),
		"tuios capture-pane "+paneArgs(sess, gate.windowID), "capture-pane", "Check the pane before you send the prompt again.")
}

func (d *Daemon) promptBoxState(sess *Session, proof mailProof) string {
	return d.inspectPromptBox(sess, proof.pty.windowID, proof, false).state()
}

func (box promptBox) state() string {
	switch {
	case box.Form:
		return "The pane shows a question."
	case box.Draft:
		return "The input box contains text."
	case box.Known && !box.Cut:
		return "The input box is empty."
	default:
		return "tuios cannot see the full input box."
	}
}

func (p *sentPrompt) floor() int64 {
	return time.Unix(0, p.At).Truncate(time.Second).UnixMilli()
}

const ambiguousTurn = -2

type promptRecord struct {
	turn  int
	path  string
	ask   transcriptview.Ask
	words string
}

func (p *sentPrompt) accepts(r promptRecord, protocol bool, indices map[string]int) bool {
	pos := p.Position
	if pos.Ticket != "" || protocol && strings.HasPrefix(r.ask.Key, "qs.") || p.Dropped != "" || r.words == "" || (r.ask.At != 0 || pos == (promptPosition{})) && r.ask.At < p.floor() {
		return false
	}
	if protocol {
		if pos.Path != "" || p.First != r.words {
			return false
		}
		if pos.After != "" {
			boundary, ok := indices[pos.After]
			return ok && r.turn > boundary
		}
		return true
	}
	if pos.Protocol || pos.Path != "" && (pos.Path != r.path || r.ask.Offset < pos.Offset) {
		return false
	}
	if r.ask.Cut {
		return false
	}
	for _, text := range []string{r.words, strings.TrimPrefix(r.words, planModeMark)} {
		if !p.Cut && p.Words == text {
			return true
		}
		if p.Cut && len(text) > sentWordsMax && strings.HasPrefix(text, p.Words) && sha256.Sum256([]byte(text)) == p.Digest {
			return true
		}
	}
	return false
}

func (r promptRecord) assign(matches []int, i int) {
	if matches[i] != -1 {
		matches[i] = ambiguousTurn
	} else {
		matches[i] = r.turn
	}
}

func (p promptPosition) matches(t ReadAgentTurn) bool {
	return !p.Staged && p.Ticket != "" && p.Ticket == t.Key && p.PID > 0 && p.PID == t.reporterPID && p.Thread != "" && p.Thread == t.Conversation
}

func answeringTurn(sent []sentPrompt, id string, turns []ReadAgentTurn, protocol bool) int {
	byID := make(map[string]int, len(sent))
	matches := make([]int, len(sent))
	for i, p := range sent {
		byID[p.ID], matches[i] = i, -1
	}
	want, ok := byID[id]
	if !ok || sent[want].Dropped != "" {
		return -1
	}
	if pos := sent[want].Position; pos.Ticket != "" {
		if !protocol {
			return -1
		}
		found := -1
		for i, t := range turns {
			if pos.matches(t) {
				if found >= 0 {
					return ambiguousTurn
				}
				found = i
			}
		}
		return found
	}
	indices := make(map[string]int)
	var records []promptRecord
	for t, turn := range turns {
		if protocol {
			indices[turn.Key] = t
		}
		for _, a := range turn.asks {
			r := promptRecord{t, turn.path, a, promptWords(a.Text)}
			if i, known := byID[a.Key]; known {
				if sent[i].accepts(r, protocol, indices) {
					r.assign(matches, i)
				}
				continue
			}
			records = append(records, r)
		}
	}
	if matches[want] != -1 {
		return matches[want]
	}
	keyed := slices.Clone(matches)
	for _, r := range records {
		candidate, previous := -1, -1
		for i := range sent {
			if keyed[i] != -1 || !sent[i].accepts(r, protocol, indices) {
				continue
			}
			if matches[i] != -1 {
				previous = i
				continue
			}
			if candidate == -1 {
				candidate = i
				continue
			}
			if candidate >= 0 {
				matches[candidate] = ambiguousTurn
			}
			matches[i], candidate = ambiguousTurn, ambiguousTurn
		}
		if candidate >= 0 {
			r.assign(matches, candidate)
		} else if candidate == -1 && previous >= 0 {
			matches[previous] = ambiguousTurn
		}
	}
	return matches[want]
}
