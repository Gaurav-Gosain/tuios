package session

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/Gaurav-Gosain/tuios/internal/agentproto"
	"github.com/Gaurav-Gosain/tuios/internal/lazyre"
	"github.com/Gaurav-Gosain/tuios/internal/oneline"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
	"github.com/Gaurav-Gosain/tuios/internal/transcript"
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
	Wait       *AgentWait `json:"wait,omitempty"`
	finishedAt int64
	Type       string `json:"type"`
	Session    string `json:"session"`
	Window     string `json:"window"`
	Name       string `json:"name"`
	// State is the state of the pane now. Open is the newest turn when it has
	// no final answer yet, with the last thing that the agent said in it.
	State string         `json:"state"`
	Open  *ReadAgentTurn `json:"open_turn,omitempty"`
	// Later is the newest turn after the answer when it ended without one.
	Later *ReadAgentTurn `json:"later_turn,omitempty"`
	Note  string         `json:"note,omitempty"`
	// Prompt says what became of the prompt that answer_to names. Turns then
	// has the turn that it went into, when that turn ended.
	Prompt *ReadAgentPrompt `json:"prompt,omitempty"`
	// Turns are finished turns, oldest first.
	Turns     []ReadAgentTurn `json:"turns"`
	Untrusted bool            `json:"untrusted"`
}

// ReadAgentTurn is one question and how its turn ended, as the record of the
// conversation says it.
type ReadAgentTurn struct {
	// Key selects this turn within the pane. Key, Question and AskedAt
	// are empty for an open turn whose question tuios did not find.
	Key string `json:"key"`
	// Harness and Conversation say which record the turn is from.
	Harness      string `json:"harness"`
	Conversation string `json:"conversation"`
	Question     string `json:"question"`
	// Started says what started the turn when no person and no mail did. The
	// question is then the last one before it. Unsure is a turn whose start
	// tuios could not read. Continued is one that went on after a compaction.
	Started   string `json:"started_by,omitempty"`
	Unsure    bool   `json:"unsure,omitempty"`
	Continued bool   `json:"continued,omitempty"`
	AskedAt   int64  `json:"asked_at,omitempty"`
	EndedAt   int64  `json:"ended_at,omitempty"`
	// End is answered, stopped, compacted, failed, length, no-message or
	// not-sure, and empty for a turn that is open.
	End    string `json:"end"`
	Detail string `json:"detail,omitempty"`
	// Earlier holds the agent messages before the last one, in record order.
	Earlier []string `json:"earlier,omitempty"`
	// Answer is the final message. A list leaves it out. CutChars is how many
	// characters of a very long one are left out before it.
	Answer   string `json:"answer,omitempty"`
	CutChars int    `json:"cut_chars,omitempty"`
	// Said is the last thing that the agent said in a turn without an answer.
	// It is not an answer.
	Said   string `json:"said,omitempty"`
	SaidAt int64  `json:"said_at,omitempty"`

	controls    []string
	reporterPID int
	keys        []string
	asks        []transcriptview.Ask
	path        string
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
	kept := sortx.DeleteFunc(s.transcripts.past[j.windowID], func(o conversationFile) bool { return o == c })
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

const conversationCacheMaxBytes = 20 << 20

var conversationCacheTTL = time.Minute

type conversationStamp struct {
	info     os.FileInfo
	size     int64
	mtime    int64
	ctime    int64
	tailHash [32]byte
}

func (a conversationStamp) same(b conversationStamp) bool {
	return a.info != nil && b.info != nil &&
		a.size == b.size && a.mtime == b.mtime && a.ctime == b.ctime &&
		a.tailHash == b.tailHash && os.SameFile(a.info, b.info)
}

//go:noinline
func statConversation(path string) (conversationStamp, bool) {
	f, err := transcript.OpenRegular(path)
	if err != nil {
		return conversationStamp{}, false
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	if err != nil {
		return conversationStamp{}, false
	}
	var buf [4096]byte
	size := fi.Size()
	off := max(int64(0), size-int64(len(buf)))
	want := int(size - off)
	if want > 0 {
		n, rerr := f.ReadAt(buf[:want], off)
		if n != want || (rerr != nil && rerr != io.EOF) {
			return conversationStamp{}, false
		}
	}
	return conversationStamp{
		info:     fi,
		size:     size,
		mtime:    fi.ModTime().UnixNano(),
		ctime:    fileCtimeNano(fi),
		tailHash: sha256.Sum256(buf[:want]),
	}, true
}

func conversationTurnsBytes(turns []ReadAgentTurn) int64 {
	n := int64(len(turns)) * int64(unsafe.Sizeof(ReadAgentTurn{}))
	for i := range turns {
		t := &turns[i]
		n += int64(len(t.Key) + len(t.Harness) + len(t.Conversation) + len(t.Question) +
			len(t.Started) + len(t.End) + len(t.Detail) + len(t.Answer) + len(t.Said) + len(t.path))
		for _, text := range t.Earlier {
			n += int64(len(text) + 16)
		}
		n += int64(len(t.keys)) * 16
		for _, k := range t.keys {
			n += int64(len(k))
		}
		n += int64(len(t.asks)) * int64(unsafe.Sizeof(transcriptview.Ask{}))
		for _, a := range t.asks {
			n += int64(len(a.Text) + len(a.Key))
		}
	}
	return max(n, 1)
}

type conversationCacheEntry struct {
	harness string
	format  string
	stamp   conversationStamp
	whole   bool
	turns   []ReadAgentTurn
	bytes   int64
	usedAt  int64
	usedSeq uint64
}

var conversationReadCache struct {
	mu         sync.Mutex
	entries    map[string]*conversationCacheEntry
	totalBytes int64
	seq        uint64
	timer      *time.Timer
}

//go:noinline
func armConversationCacheTimerLocked(now int64) {
	if len(conversationReadCache.entries) == 0 {
		if conversationReadCache.timer != nil {
			conversationReadCache.timer.Stop()
			conversationReadCache.timer = nil
		}
		return
	}
	if conversationReadCache.timer != nil {
		return
	}
	var oldest int64
	for _, e := range conversationReadCache.entries {
		if oldest == 0 || e.usedAt < oldest {
			oldest = e.usedAt
		}
	}
	wait := max(time.Duration(oldest+int64(conversationCacheTTL)-now), time.Millisecond)
	conversationReadCache.timer = time.AfterFunc(wait, sweepConversationCache)
}

func sweepConversationCache() {
	now := time.Now().UnixNano()
	conversationReadCache.mu.Lock()
	conversationReadCache.timer = nil
	evictConversationCacheLocked(now, 0)
	armConversationCacheTimerLocked(now)
	conversationReadCache.mu.Unlock()
}

//go:noinline
func evictConversationCacheLocked(now, need int64) {
	cutoff := now - int64(conversationCacheTTL)
	for path, e := range conversationReadCache.entries {
		if e.usedAt <= cutoff {
			conversationReadCache.totalBytes -= e.bytes
			delete(conversationReadCache.entries, path)
		}
	}
	for conversationReadCache.totalBytes+need > conversationCacheMaxBytes && len(conversationReadCache.entries) > 0 {
		var oldestPath string
		var oldestSeq uint64
		for path, e := range conversationReadCache.entries {
			if oldestPath == "" || e.usedSeq < oldestSeq {
				oldestPath, oldestSeq = path, e.usedSeq
			}
		}
		conversationReadCache.totalBytes -= conversationReadCache.entries[oldestPath].bytes
		delete(conversationReadCache.entries, oldestPath)
	}
}

func (c conversationFile) read(enough func([]ReadAgentTurn) bool) ([]ReadAgentTurn, bool, error) {
	stamp, hasStamp := statConversation(c.path)
	if hasStamp {
		now := time.Now().UnixNano()
		conversationReadCache.mu.Lock()
		e := conversationReadCache.entries[c.path]
		if e != nil && now-e.usedAt > int64(conversationCacheTTL) {
			conversationReadCache.totalBytes -= e.bytes
			delete(conversationReadCache.entries, c.path)
			armConversationCacheTimerLocked(now)
			e = nil
		}
		if e != nil && e.harness == c.harness && e.format == c.format && e.stamp.same(stamp) && (e.whole || enough(e.turns)) {
			conversationReadCache.seq++
			e.usedAt, e.usedSeq = now, conversationReadCache.seq
			out, whole := append([]ReadAgentTurn(nil), e.turns...), e.whole
			conversationReadCache.mu.Unlock()
			return out, whole, nil
		}
		conversationReadCache.mu.Unlock()
	}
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
				End: q.End, Detail: printableLine(oneline.Clip(q.Detail)), Earlier: q.Earlier, Answer: q.Answer, CutChars: q.CutFront, keys: keys, asks: q.Asks, path: c.path,
				Started: q.Started, Unsure: q.Unsure, Continued: q.Continued,
			}
			if q.End != transcriptview.EndAnswered {
				out[i].Said, out[i].SaidAt = q.Said, q.SaidAt
			}
			if q.End == "" {
				out[i].EndedAt = 0
			}
		}
		return out
	}
	opts := transcriptview.Options{Clean: transcriptText, CleanLines: maskSecretLines, Format: c.format}
	qs, whole, err := transcriptview.ReadQuestions(c.path, opts, func(qs []transcriptview.Question) bool { return enough(turns(qs)) })
	res := turns(qs)
	if err == nil && hasStamp {
		if stamp2, ok := statConversation(c.path); ok && stamp.same(stamp2) {
			size := conversationTurnsBytes(res)
			if size <= conversationCacheMaxBytes {
				now := time.Now().UnixNano()
				conversationReadCache.mu.Lock()
				if conversationReadCache.entries == nil {
					conversationReadCache.entries = make(map[string]*conversationCacheEntry)
				}
				old := conversationReadCache.entries[c.path]
				keep := old == nil || !old.stamp.same(stamp) || old.harness != c.harness || old.format != c.format || whole || (!old.whole && len(res) >= len(old.turns))
				if keep {
					if old != nil {
						conversationReadCache.totalBytes -= old.bytes
						delete(conversationReadCache.entries, c.path)
					}
					evictConversationCacheLocked(now, size)
					conversationReadCache.seq++
					conversationReadCache.entries[c.path] = &conversationCacheEntry{
						harness: c.harness,
						format:  c.format,
						stamp:   stamp,
						whole:   whole,
						turns:   append([]ReadAgentTurn(nil), res...),
						bytes:   size,
						usedAt:  now,
						usedSeq: conversationReadCache.seq,
					}
					conversationReadCache.totalBytes += size
					armConversationCacheTimerLocked(now)
				}
				conversationReadCache.mu.Unlock()
			}
		}
	}
	return res, whole, err
}

func questionKey(conversation, key string) string {
	if key == "" {
		return ""
	}
	return conversation + "." + key
}

type protocolTurns struct {
	mu    sync.Mutex
	panes map[string]*protocolHistory
}

type protocolHistory struct {
	Current  string             `json:"current,omitempty"`
	Turns    []ReadAgentTurn    `json:"turns,omitempty"`
	Controls []protocolControls `json:"controls,omitempty"`
}

type protocolControls struct {
	Verbs []string `json:"verbs,omitempty"`
	PID   int      `json:"pid,omitempty"`
}

func (p *protocolTurns) handoffState() map[string]protocolHistory {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make(map[string]protocolHistory, len(p.panes))
	for window, h := range p.panes {
		rec := protocolHistory{Current: h.Current, Turns: slices.Clone(h.Turns)}
		for i := range h.Turns {
			rec.Controls = append(rec.Controls, protocolControls{Verbs: h.Turns[i].controls, PID: h.Turns[i].reporterPID})
		}
		out[window] = rec
	}
	return out
}

func (p *protocolTurns) restore(panes map[string]protocolHistory) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.panes = make(map[string]*protocolHistory, len(panes))
	for window, h := range panes {
		for i := range h.Turns {
			h.Turns[i].joinSelf()
			if i < len(h.Controls) {
				h.Turns[i].controls, h.Turns[i].reporterPID = h.Controls[i].Verbs, h.Controls[i].PID
			}
		}
		h.Controls = nil
		p.panes[window] = &h
	}
}

func (t *ReadAgentTurn) joinSelf() {
	t.keys, t.asks = []string{t.Key}, []transcriptview.Ask{{Key: t.Key, Text: t.Question, At: t.AskedAt}}
}

func (d *Daemon) noteProtocolTurn(window string, r *agentproto.TurnRecord, pid int) {
	if r == nil || r.Key == "" || d.paneProtocol(window) == "" {
		return
	}
	now := time.Now().UnixMilli()
	t := ReadAgentTurn{
		controls: r.Controls, reporterPID: pid,
		Key: printableClaim(r.Key, 64), Harness: d.protocolHarness(window), Conversation: printableClaim(r.Conversation, 128),
		Question: attentionText(r.Question, 4*activityTextMax), AskedAt: now, Detail: printableLine(oneline.Clip(r.Detail)),
	}
	queued := strings.HasPrefix(t.Key, "qs.")
	finishOnly := false
	if queued {
		if r.QueueDraft != "" || r.Key != t.Key || r.Conversation != t.Conversation || pid <= 0 || t.Conversation == "" {
			return
		}
		if p, ok := d.queue.sent.byTicket(t.Key); ok {
			if p.Window != window || !p.Position.matches(t) {
				return
			}
		} else {
			if r.Stop == "" {
				return
			}
			finishOnly = true
		}
	}
	t.joinSelf()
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
	d.protoTurns.record(window, t, finishOnly)
	if queued && !finishOnly {
		d.queue.protocolReceipt(window, r, pid)
	} else if !queued {
		d.legacyReceipt(window)
	}
}

func (p *protocolTurns) add(window string, t ReadAgentTurn) {
	p.record(window, t, false)
}

func (p *protocolTurns) record(window string, t ReadAgentTurn, finishOnly bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if finishOnly && p.panes[window] == nil {
		return
	}
	if p.panes == nil {
		p.panes = make(map[string]*protocolHistory)
	}
	h := p.panes[window]
	if h == nil {
		h = &protocolHistory{Current: t.Conversation}
		p.panes[window] = h
	}
	turns := h.Turns
	matchIdx := -1
	for idx, o := range turns {
		if o.Key == t.Key {
			matchIdx = idx
			break
		}
	}
	if i := matchIdx; i >= 0 {
		if strings.HasPrefix(t.Key, "qs.") && (turns[i].reporterPID != t.reporterPID || turns[i].Conversation != t.Conversation) {
			return
		}
		if turns[i].End != "" || t.End == "" {
			return
		}
		t.AskedAt, t.asks = turns[i].AskedAt, turns[i].asks
		turns[i] = t
	} else {
		if finishOnly {
			return
		}
		if t.End == "" {
			h.Current = t.Conversation
		}
		turns = append(turns, t)
	}
	held := 0
	for i := len(turns) - 1; i >= 0; i-- {
		if held += len(turns[i].Answer); i < len(turns)-1 && (held > protocolTurnsBytes || len(turns)-i > protocolTurnsKept) {
			turns = slices.Delete(turns, 0, i+1)
			break
		}
	}
	h.Turns = turns
}

func (p *protocolTurns) read(window string) ([]ReadAgentTurn, string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if h := p.panes[window]; h != nil {
		return slices.Clone(h.Turns), h.Current
	}
	return nil, ""
}

func (p *protocolTurns) forget(window string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.panes, window)
}

func (d *Daemon) protocolHarness(window string) string {
	if sess := d.sessionHoldingWindow(window); sess != nil {
		if w, ok := findWindowStatePtr(sess.GetState(), window); ok && w.AgentHarness != "" {
			return w.AgentHarness
		}
	}
	return d.paneProtocol(window)
}

func (d *Daemon) noteReadFinish(cs *connState, window string, at int64) {
	if at == 0 || cs == nil || cs.viaLink {
		return
	}
	reader := d.newsReader(cs)
	if reader == "" {
		return
	}
	t := &d.ends
	key := reader + " " + window
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.at[key] < at {
		t.stampLocked(key, time.Unix(0, at))
	}
}

func (r *ReadAgentResult) showEarlier(show bool) *ReadAgentResult {
	if !show {
		for i := range r.Turns {
			r.Turns[i].Earlier = nil
		}
		if r.Open != nil {
			r.Open.Earlier = nil
		}
		if r.Later != nil {
			r.Later.Earlier = nil
		}
	}
	return r
}

func (d *Daemon) verbReadAgent(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session string `json:"session"`
		Window  string `json:"window"`
		List    int    `json:"list"`
		Turn    string `json:"turn"`
		Earlier bool   `json:"earlier"`

		AnswerTo string `json:"answer_to"`
		Wait     string `json:"wait"`
		Timeout  int    `json:"timeout"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	switch {
	case p.List > 0 && p.Earlier:
		return nil, invalidParam("earlier", "Choose a turn before you request earlier messages. Omit list.")
	case p.List < 0 || p.List > readAgentMaxList:
		return nil, invalidParam("list", "list is 1 to "+strconv.Itoa(readAgentMaxList)+" finished turns")
	case p.List > 0 && p.Turn != "":
		return nil, invalidParam("turn", "give list or turn, not both")
	case p.AnswerTo != "" && (p.List > 0 || p.Turn != ""):
		return nil, invalidParam("answer_to", "give answer_to without list and turn")
	case p.AnswerTo == "" && (p.Wait != "" || p.Timeout != 0):
		return nil, invalidParam("wait", "wait and timeout go with answer_to")
	case p.Wait != "" && p.Wait != waitForAnswer && p.Wait != waitForTaken:
		return nil, invalidParam("wait", "wait is answer or taken", waitForAnswer, waitForTaken)
	case p.Timeout < 0:
		return nil, invalidParam("timeout", "timeout is milliseconds and cannot be negative")
	case p.AnswerTo != "":
		return d.readAnswer(cs, p.Session, p.Window, p.AnswerTo, p.Wait, p.Timeout, p.Earlier)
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
	turns, whole, verr := d.conversationTurns(sess, &w, p.Turn, p.Turn != "" || p.List > 0, enough)
	if verr != nil {
		return nil, verr
	}
	older := false
	if p.Turn == "" && d.paneProtocol(w.ID) == "" {
		older = len(sess.olderConversations(&w, d.frontWrote(sess, &w))) > 0
	}
	out := &ReadAgentResult{
		Type: "agent_read", Session: sess.Name(), Window: w.ID, Name: firstNonEmpty(windowLabelOf(&w), shortWindowID(w.ID)),
		Wait: d.queue.deliveryWait(w.ID), State: w.ShownAgentState().Name(), Turns: []ReadAgentTurn{}, Untrusted: true,
	}
	switch {
	case p.Turn != "":
		i := pickKey(turns, p.Turn)
		if i < 0 {
			return nil, noTurnError(sess, &w, p.Turn, whole)
		}
		d.crewInteraction(cs, sess, "read", w.ID, "")
		if turns[i].End == "" {
			out.Open = &turns[i]
		} else {
			out.Turns = turns[i : i+1]
		}
		return out.showEarlier(p.Earlier), nil
	case p.List > 0:
		out.finished(turns, want, func(t ReadAgentTurn) bool { return true })
		for i := range out.Turns {
			out.Turns[i].Answer, out.Turns[i].CutChars, out.Turns[i].Said, out.Turns[i].SaidAt = "", 0, "", 0
		}
	default:
		out.finished(turns, 1, func(t ReadAgentTurn) bool { return t.End == transcriptview.EndAnswered })
		if len(out.Turns) > 0 && out.Open == nil && out.Later == nil && finishState(w.ShownAgentState()) {
			d.noteReadFinish(cs, w.ID, w.AgentStateAt)
		}
	}
	if len(out.Turns) == 0 {
		out.Note = "The agent in this pane has not answered yet."
		if !whole {
			out.Note = "tuios found no finished answer in the part it searched."
		}
		if d.paneProtocol(w.ID) != "" && len(turns) == 0 {
			out.Note = "This pane reported no turn. A pane that an older tuios started cannot report them."
		}
		if older && p.List == 0 {
			out.Note += " To see older turns, run tuios read-agent " + paneArgs(sess, w.ID) + " --list 10"
		}
	}
	if !whole && len(out.Turns) < want {
		out.Note = strings.TrimSpace(out.Note + " tuios searches the last 32 MiB of each file. Older turns can be missing.")
	}
	d.crewInteraction(cs, sess, "read", w.ID, "")
	return out.showEarlier(p.Earlier), nil
}

func pickKey(turns []ReadAgentTurn, key string) int {
	for i, t := range turns {
		if slices.Contains(t.keys, key) {
			return i
		}
	}
	return -1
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
			r.Later = &t
		}
	}
}

func (d *Daemon) conversationTurns(sess *Session, w *WindowState, key string, older bool, enough func([]ReadAgentTurn) bool) ([]ReadAgentTurn, bool, *verbError) {
	if d.paneProtocol(w.ID) != "" {
		turns, now := d.protoTurns.read(w.ID)
		if len(turns) == 0 {
			entries, _, _ := d.activity.read(sess.ID, w.ID)
			for _, e := range entries {
				if e.Kind == ActivityPrompt || e.Kind == ActivityTurnEnd {
					return nil, false, verbErrCmdVerb(ErrVerbNoTranscript, "this pane cannot supply answers", "tuios capture-pane "+paneArgs(sess, w.ID), "capture-pane", "The pane reports activity without turn records. Read its screen with the command below.")
				}
			}
		}
		if !older && key == "" {
			turns = sortx.DeleteFunc(turns, func(t ReadAgentTurn) bool { return t.Conversation != now })
		}
		return turns, true, nil
	}
	files, verr := d.conversationFiles(sess, w, older)
	if verr != nil {
		return nil, false, verr
	}
	if key == "" {
		var turns []ReadAgentTurn
		allWhole := true
		for _, f := range files {
			older, whole, err := f.read(func(ts []ReadAgentTurn) bool { return enough(slices.Concat(ts, turns)) })
			if err != nil {
				if len(files) > 1 {
					continue
				}
				return nil, false, conversationError(sess, w, err)
			}
			turns, allWhole = slices.Concat(older, turns), allWhole && whole
			if enough(turns) {
				break
			}
		}
		return turns, allWhole, nil
	}
	allWhole := true
	for _, f := range files {
		turns, whole, err := f.read(enough)
		if err != nil {
			continue
		}
		allWhole = allWhole && whole
		if pickKey(turns, key) >= 0 {
			return turns, whole, nil
		}
	}
	return nil, allWhole, nil
}

var questionHarnesses = []string{"claude-code", "codex", "antigravity"}

func (s *Session) joinedConversation(window string) (conversationFile, bool) {
	path, harnessID, format, _, _, joined := s.transcriptViewOf(window)
	return conversationFile{path: path, harness: harnessID, format: format}, joined && transcriptview.Known(format) && slices.Contains(questionHarnesses, harnessID)
}

func (s *Session) olderConversations(w *WindowState, wrote func(conversationFile) bool) []conversationFile {
	past := s.pastConversations(w.ID)
	slices.Reverse(past)
	now, ok := s.joinedConversation(w.ID)
	if !ok {
		return past
	}
	past = sortx.DeleteFunc(past, func(c conversationFile) bool { return c.path == now.path })
	if !isCurrent(w, now) || !wrote(now) {
		past = append([]conversationFile{now}, past...)
	}
	return past
}

func (d *Daemon) conversationFiles(sess *Session, w *WindowState, older bool) ([]conversationFile, *verbError) {
	wrote := d.frontWrote(sess, w)
	var files []conversationFile
	if now, ok := sess.joinedConversation(w.ID); ok && isCurrent(w, now) && wrote(now) {
		files = append(files, now)
	}
	past := sess.olderConversations(w, wrote)
	if older {
		files = append(files, past...)
	}
	files = sortx.DeleteFunc(files, func(f conversationFile) bool { return !slices.Contains(questionHarnesses, f.harness) })
	if len(files) > 0 || len(past) > 0 {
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

func isCurrent(w *WindowState, c conversationFile) bool {
	if w.AgentHarness == "" || w.AgentHarness != c.harness {
		return false
	}
	if w.AgentSessionID == "" || w.AgentSessionHarness != c.harness {
		return true
	}
	base := strings.TrimSuffix(filepath.Base(c.path), ".jsonl")
	if c.harness == "codex" {
		return base == w.AgentSessionID || strings.HasPrefix(base, "rollout-") && strings.HasSuffix(base, "-"+w.AgentSessionID)
	}
	return strings.Contains(c.path, w.AgentSessionID)
}

var paneShells = []string{"sh", "bash", "zsh", "fish", "dash", "ksh", "nu", "pwsh"}

func (s *Session) transcriptReporter(window string) harnessProc {
	var ptyID string
	s.withWindowState(window, func(w WindowState, _ bool) { ptyID = w.PTYID })
	if pty := s.GetPTY(ptyID); pty != nil {
		if pid, ok := freshForegroundPGID(pty.ShellPID()); ok && pid > 1 {
			return readHarnessProc(pid)
		}
	}
	return harnessProc{}
}

func (d *Daemon) frontWrote(sess *Session, w *WindowState) func(conversationFile) bool {
	unknown := func(conversationFile) bool { return false }
	pty := sess.GetPTY(w.PTYID)
	if pty == nil {
		return unknown
	}
	if _, _, remote := pty.remoteForeground(); remote {
		return unknown
	}
	info, running := d.foregroundResolver(sess)(w.PTYID)
	if !running {
		return unknown
	}
	det, known := d.agentMatcher.identifyDetail(info)
	pid := info.pid
	if known {
		pid = det.proc.pid
	} else if info.atShell() && plainShell(info) {
		return unknown
	}
	return func(c conversationFile) bool {
		if known && det.harness != c.harness {
			return false
		}
		sess.transcripts.mu.Lock()
		j := sess.transcripts.joins[w.ID]
		if j == nil || j.reader.Path() != c.path {
			sess.transcripts.mu.Unlock()
			return false
		}
		owner := j.owner
		sess.transcripts.mu.Unlock()
		if c.harness != "codex" && owner.timed && (owner.pid == info.pid || owner.pid == pid) && !owner.exited() {
			return true
		}
		proc := readHarnessProc(pid)
		if !proc.timed || !hasConversationOpen(pid, c.path) || proc.exited() {
			return false
		}
		sess.transcripts.mu.Lock()
		defer sess.transcripts.mu.Unlock()
		if sess.transcripts.joins[w.ID] != j {
			return false
		}
		j.owner = proc
		return true
	}
}

func hasConversationOpen(pid int, path string) bool {
	if runtime.GOOS != "linux" || pid <= 1 {
		return false
	}
	dir := "/proc/" + strconv.Itoa(pid) + "/fd"
	fds, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, fd := range fds {
		if target, err := os.Readlink(dir + "/" + fd.Name()); err == nil && target == path {
			return true
		}
	}
	return false
}

func plainShell(info foregroundInfo) bool {
	if len(info.argv) == 0 {
		return false
	}
	found := false
	for _, a := range info.argv[1:] {
		if !strings.HasPrefix(a, "-") || a == "-c" {
			found = true
			break
		}
	}
	if found {
		return false
	}
	return slices.Contains(paneShells, strings.TrimPrefix(filepath.Base(info.argv[0]), "-"))
}

func conversationError(sess *Session, w *WindowState, err error) *verbError {
	why := "could not read the conversation of window " + shortWindowID(w.ID)
	if errors.Is(err, transcriptview.ErrNoFile) {
		why = "the conversation file of window " + shortWindowID(w.ID) + " is not there"
	}
	return verbErrCmdVerb(ErrVerbNoTranscript, why, "tuios capture-pane "+paneArgs(sess, w.ID), "capture-pane", "Nothing was read. Read the screen of the pane with the command below.")
}

func noTurnError(sess *Session, w *WindowState, key string, whole bool) *verbError {
	detail := "Run the command below and copy a key from the list."
	if !whole {
		detail = "tuios searches the last 32 MiB of each file. The turn can be older. " + detail
	}
	return verbErrParamCmd(ErrVerbInvalidParams, "tuios did not find a turn with the key "+echoName(key), "turn", "tuios read-agent "+paneArgs(sess, w.ID)+" --list 10", detail)
}
