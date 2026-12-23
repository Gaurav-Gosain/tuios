package session

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/agentproto"
	"github.com/Gaurav-Gosain/tuios/internal/lazyre"
	"github.com/Gaurav-Gosain/tuios/internal/oneline"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

const (
	readAgentMaxList   = 50
	conversationsKept  = 8
	protocolTurnsKept  = 16
	protocolTurnsBytes = 1 << 20
)

// ReadAgentResult is the reply of read-agent.
type ReadAgentResult struct {
	Type    string `json:"type"`
	Session string `json:"session"`
	Window  string `json:"window"`
	Name    string `json:"name"`
	// State is the state of the pane now. Open is the newest turn when it has
	// no final answer yet, with the last thing that the agent said in it.
	State string         `json:"state"`
	Open  *ReadAgentTurn `json:"open_turn,omitempty"`
	Note  string         `json:"note,omitempty"`
	// Turns are finished turns, oldest first.
	Turns     []ReadAgentTurn `json:"turns"`
	Untrusted bool            `json:"untrusted"`
}

// ReadAgentTurn is one question and how its turn ended, as the record of the
// conversation says it.
type ReadAgentTurn struct {
	// Key is the id of the question in the record. Key, Question and AskedAt
	// are empty for an open turn whose question tuios did not find.
	Key string `json:"key"`
	// Harness and Conversation say which record the turn is from.
	Harness      string `json:"harness"`
	Conversation string `json:"conversation"`
	Question     string `json:"question"`
	AskedAt      int64  `json:"asked_at,omitempty"`
	EndedAt      int64  `json:"ended_at,omitempty"`
	// End is answered, stopped, compacted, failed or no-message, and empty for
	// a turn that is open.
	End    string `json:"end"`
	Detail string `json:"detail,omitempty"`
	// Answer is the final message. A list leaves it out. CutChars is how many
	// characters of a very long one are left out before it.
	Answer   string `json:"answer,omitempty"`
	CutChars int    `json:"cut_chars,omitempty"`
	// Said is the last thing that the agent said in an open turn. It is not an
	// answer.
	Said   string `json:"said,omitempty"`
	SaidAt int64  `json:"said_at,omitempty"`

	keys []string
}

type conversationFile struct {
	path    string
	harness string
	format  string
}

func (s *Session) keepConversationLocked(j *transcriptJoin) {
	if j.session != "" {
		return
	}
	c := conversationFile{path: j.reader.Path(), harness: j.harness, format: j.format}
	kept := slices.DeleteFunc(s.transcripts.past[j.windowID], func(o conversationFile) bool { return o == c })
	if s.transcripts.past == nil {
		s.transcripts.past = make(map[string][]conversationFile)
	}
	kept = append(kept, c)
	s.transcripts.past[j.windowID] = kept[max(0, len(kept)-conversationsKept):]
}

func (s *Session) pastConversations(window string) []conversationFile {
	s.transcripts.mu.Lock()
	defer s.transcripts.mu.Unlock()
	return slices.Clone(s.transcripts.past[window])
}

var conversationID = lazyre.New(`[0-9a-fA-F]{8}(?:-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}`)

func (c conversationFile) id() string {
	if ids := conversationID().FindAllString(c.path, -1); len(ids) > 0 {
		return ids[len(ids)-1]
	}
	name := c.path[strings.LastIndexAny(c.path, "/\\")+1:]
	return strings.TrimSuffix(name, ".jsonl")
}

func (c conversationFile) read(enough func([]ReadAgentTurn) bool) ([]ReadAgentTurn, bool, error) {
	id := c.id()
	turns := func(qs []transcriptview.Question) []ReadAgentTurn {
		out := make([]ReadAgentTurn, len(qs))
		for i, q := range qs {
			keys := make([]string, len(q.Keys))
			for k, key := range q.Keys {
				keys[k] = questionKey(id, key)
			}
			out[i] = ReadAgentTurn{
				Key: questionKey(id, q.Key), Harness: c.harness, Conversation: id, Question: q.Text, AskedAt: q.AskedAt, EndedAt: q.EndedAt,
				End: q.End, Detail: printableLine(oneline.Clip(q.Detail)), Answer: q.Answer, CutChars: q.CutFront, keys: keys,
			}
			if q.End == "" {
				out[i].EndedAt, out[i].Said, out[i].SaidAt = 0, q.Said, q.SaidAt
			}
		}
		return out
	}
	opts := transcriptview.Options{Clean: transcriptText, CleanLines: maskSecretLines, Format: c.format}
	qs, whole, err := transcriptview.ReadQuestions(c.path, opts, func(qs []transcriptview.Question) bool { return enough(turns(qs)) })
	return turns(qs), whole, err
}

func questionKey(conversation, key string) string {
	if key == "" {
		return ""
	}
	if conversationID().MatchString(key) {
		return key
	}
	return conversation + "." + key
}

type protocolTurns struct {
	mu    sync.Mutex
	panes map[string][]ReadAgentTurn
}

func (d *Daemon) noteProtocolTurn(window string, r *agentproto.TurnRecord) {
	if r == nil || r.Key == "" || d.paneProtocol(window) == "" {
		return
	}
	now := time.Now().UnixMilli()
	t := ReadAgentTurn{
		Key: printableClaim(r.Key, 64), Harness: d.protocolHarness(window), Conversation: printableClaim(r.Conversation, 128),
		Question: attentionText(r.Question, 4*activityTextMax), AskedAt: now, Detail: printableLine(oneline.Clip(r.Detail)),
	}
	t.keys = []string{t.Key}
	if r.Stop != "" {
		answer, cut := oneline.KeepEnd(strings.TrimSpace(transcriptText(r.Answer)), transcriptview.LongTextMax)
		t.EndedAt, t.Answer, t.CutChars = now, strings.Clone(answer), max(r.CutFront, 0)+cut
		switch {
		case r.Stop == agentproto.StopCancelled:
			t.End = transcriptview.EndStopped
		case r.Stop != agentproto.StopFinished:
			t.End = transcriptview.EndFailed
		case answer == "":
			t.End = transcriptview.EndNoMessage
		default:
			t.End = transcriptview.EndAnswered
		}
	}
	d.protoTurns.add(window, t)
}

func (p *protocolTurns) add(window string, t ReadAgentTurn) {
	p.mu.Lock()
	defer p.mu.Unlock()
	turns := p.panes[window]
	if i := slices.IndexFunc(turns, func(o ReadAgentTurn) bool { return o.Key == t.Key }); i >= 0 {
		if turns[i].End == "" && t.End != "" {
			t.AskedAt = turns[i].AskedAt
			turns[i] = t
		}
		return
	}
	turns = append(turns, t)
	held := 0
	for i := len(turns) - 1; i >= 0; i-- {
		if held += len(turns[i].Answer); i < len(turns)-1 && (held > protocolTurnsBytes || len(turns)-i > protocolTurnsKept) {
			turns = slices.Delete(turns, 0, i+1)
			break
		}
	}
	if p.panes == nil {
		p.panes = make(map[string][]ReadAgentTurn)
	}
	p.panes[window] = turns
}

func (p *protocolTurns) read(window string) []ReadAgentTurn {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.panes[window])
}

func (p *protocolTurns) forget(window string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.panes, window)
}

func (d *Daemon) protocolHarness(window string) string {
	if sess := d.sessionHoldingWindow(window); sess != nil {
		if w, ok := findWindowState(sess.GetState(), window); ok && w.AgentHarness != "" {
			return w.AgentHarness
		}
	}
	return d.paneProtocol(window)
}

func (d *Daemon) verbReadAgent(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session string `json:"session"`
		Window  string `json:"window"`
		List    int    `json:"list"`
		Turn    string `json:"turn"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	switch {
	case p.List < 0 || p.List > readAgentMaxList:
		return nil, invalidParam("list", "list is 1 to "+strconv.Itoa(readAgentMaxList)+" finished turns")
	case p.List > 0 && p.Turn != "":
		return nil, invalidParam("turn", "give list or turn, not both")
	}
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}
	w, _, verr := d.resolveWindowPTY(sess, p.Window)
	if verr != nil {
		return nil, verr
	}
	want := max(p.List, 1)
	enough := func(turns []ReadAgentTurn) bool {
		if p.Turn != "" {
			return pickKey(turns, p.Turn) >= 0
		}
		n := 0
		for _, t := range turns {
			if t.End == transcriptview.EndAnswered || p.List > 0 && t.End != "" {
				n++
			}
		}
		return n >= want
	}
	turns, whole, verr := d.conversationTurns(sess, w, p.Turn, enough)
	if verr != nil {
		return nil, verr
	}
	out := &ReadAgentResult{
		Type: "agent_read", Session: sess.Name(), Window: w.ID, Name: firstNonEmpty(windowLabelOf(w), shortWindowID(w.ID)),
		State: w.ShownAgentState().Name(), Turns: []ReadAgentTurn{}, Untrusted: true,
	}
	switch {
	case p.Turn != "":
		i := pickKey(turns, p.Turn)
		if i < 0 {
			return nil, noTurnError(sess, w, p.Turn, whole)
		}
		if turns[i].End == "" {
			out.Open = &turns[i]
		} else {
			out.Turns = turns[i : i+1]
		}
		return out, nil
	case p.List > 0:
		out.finished(turns, want, func(t ReadAgentTurn) bool { return true })
		for i := range out.Turns {
			out.Turns[i].Answer, out.Turns[i].CutChars = "", 0
		}
	default:
		out.finished(turns, 1, func(t ReadAgentTurn) bool { return t.End == transcriptview.EndAnswered })
	}
	if len(out.Turns) == 0 {
		out.Note = strings.TrimSpace("This conversation has no finished answer yet. " + out.Note)
	}
	if !whole && len(out.Turns) < want {
		out.Note = strings.TrimSpace(out.Note + " tuios reads only the last 32 MB of a conversation.")
	}
	return out, nil
}

func pickKey(turns []ReadAgentTurn, key string) int {
	return slices.IndexFunc(turns, func(t ReadAgentTurn) bool { return slices.Contains(t.keys, key) })
}

func (r *ReadAgentResult) finished(turns []ReadAgentTurn, want int, match func(ReadAgentTurn) bool) {
	last := -1
	for i, t := range turns {
		if t.End != "" && match(t) {
			r.Turns = append(r.Turns, t)
			last = i
		}
	}
	r.Turns = r.Turns[max(0, len(r.Turns)-want):]
	for _, t := range turns[last+1:] {
		if t.End == "" {
			r.Open = &t
		} else {
			r.Note = "A later question ended without an answer (" + endWords(t) + "): " + t.Question
		}
	}
}

func endWords(t ReadAgentTurn) string {
	words := map[string]string{
		transcriptview.EndStopped: "a person stopped it", transcriptview.EndCompacted: "a compaction broke it off",
		transcriptview.EndFailed: "it failed", transcriptview.EndNoMessage: "it has no final message",
	}[t.End]
	if t.Detail != "" && t.End == transcriptview.EndFailed {
		words += ": " + t.Detail
	}
	return words
}

func (d *Daemon) conversationTurns(sess *Session, w WindowState, key string, enough func([]ReadAgentTurn) bool) ([]ReadAgentTurn, bool, *verbError) {
	if d.paneProtocol(w.ID) != "" {
		turns := d.protoTurns.read(w.ID)
		if n := len(turns); key == "" && n > 0 {
			now := turns[n-1].Conversation
			turns = slices.DeleteFunc(turns, func(t ReadAgentTurn) bool { return t.Conversation != now })
		}
		return turns, true, nil
	}
	files, verr := d.conversationFiles(sess, w, key != "")
	if verr != nil {
		return nil, false, verr
	}
	allWhole := true
	for _, f := range files {
		turns, whole, err := f.read(enough)
		if err != nil {
			if key != "" {
				continue
			}
			return nil, false, conversationError(sess, w, err)
		}
		allWhole = allWhole && whole
		if key == "" || pickKey(turns, key) >= 0 {
			return turns, whole, nil
		}
	}
	return nil, allWhole, nil
}

var questionHarnesses = []string{"claude-code", "codex", "antigravity"}

func (d *Daemon) conversationFiles(sess *Session, w WindowState, older bool) ([]conversationFile, *verbError) {
	past := sess.pastConversations(w.ID)
	slices.Reverse(past)
	var files []conversationFile
	path, opts, joined := d.transcriptOptions(sess, w.ID)
	if joined {
		_, harnessID, _, _, _, _ := sess.transcriptViewOf(w.ID)
		now := conversationFile{path: path, harness: harnessID, format: opts.Format}
		if isCurrent(w, now) {
			files = append(files, now)
		} else {
			past = append([]conversationFile{now}, past...)
		}
	}
	if older {
		files = append(files, past...)
	} else if len(files) == 0 && !isAgentWindow(w) && len(past) > 0 {
		files = past[:1]
	}
	files = slices.DeleteFunc(files, func(f conversationFile) bool { return !slices.Contains(questionHarnesses, f.harness) })
	if len(files) > 0 {
		return files, nil
	}
	hint := &VerbHint{Verb: "capture-pane", Command: "tuios capture-pane " + paneArgs(sess, w.ID)}
	harnessID := firstNonEmpty(w.AgentHarness, w.AgentSessionHarness)
	switch {
	case harnessID == "":
		hint.Detail = "Nothing was read. No agent runs in this pane. Read its screen with the command below."
		return nil, hintedVerbError(ErrVerbNoTranscript, "window "+shortWindowID(w.ID)+" runs no agent", hint)
	case !slices.Contains(questionHarnesses, harnessID):
		hint.Detail = "Nothing was read. read-agent reads Claude Code, Codex, Antigravity and protocol panes. Read the screen of this pane with the command below."
		return nil, hintedVerbError(ErrVerbUnsupportedHarness, "read-agent cannot read the conversation of "+echoName(harnessID), hint)
	}
	hint.Detail = "Nothing was read. A new conversation has no file before its first question. When this stays, install the hooks with tuios integration install " + harnessID + " and start the agent again. Read the screen with the command below."
	return nil, hintedVerbError(ErrVerbNoTranscript, "tuios knows no conversation file of the agent in window "+shortWindowID(w.ID)+" yet", hint)
}

func isCurrent(w WindowState, c conversationFile) bool {
	if w.AgentHarness != "" && w.AgentHarness != c.harness {
		return false
	}
	return w.AgentSessionID == "" || w.AgentSessionHarness != c.harness || strings.Contains(c.path, w.AgentSessionID)
}

func conversationError(sess *Session, w WindowState, err error) *verbError {
	why := "could not read the conversation of window " + shortWindowID(w.ID)
	if errors.Is(err, transcriptview.ErrNoFile) {
		why = "the conversation file of window " + shortWindowID(w.ID) + " is not there"
	}
	return hintedVerbError(ErrVerbNoTranscript, why, &VerbHint{
		Verb: "capture-pane", Command: "tuios capture-pane " + paneArgs(sess, w.ID), Detail: "Nothing was read. Read the screen of the pane with the command below.",
	})
}

func noTurnError(sess *Session, w WindowState, key string, whole bool) *verbError {
	detail := "The keys come from read-agent with list. Nothing was read."
	if !whole {
		detail += " tuios reads only the last 32 MB of a conversation, so an older turn is not found."
	}
	return hintedVerbError(ErrVerbInvalidParams, "no conversation of this pane has a question with the key "+echoName(key), &VerbHint{
		Param: "turn", Command: "tuios read-agent " + paneArgs(sess, w.ID) + " --list 10", Detail: detail,
	})
}
