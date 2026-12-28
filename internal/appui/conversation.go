package appui

import (
	"errors"
	"slices"
	"sort"
	"strings"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

// Entry is one item of an agent's conversation, as agent-transcript sends
// it.
type Entry = transcriptview.Entry

// Page is one reply of agent-transcript.
type Page struct {
	Entries []Entry `json:"entries"`
	// Cursor is what to send as after to read what comes next.
	Cursor string `json:"cursor"`
	// Older is what to send as before to read the page before this one,
	// empty when the page starts at the first entry.
	Older string `json:"older"`
	// Reset says the cursor sent is not one of the file as it is now, so
	// the entries are the newest ones and the list starts again.
	Reset bool `json:"reset"`
	// More says a read after a cursor stopped before the end.
	More bool `json:"more"`
}

// TranscriptPage is how many entries one read asks for.
const TranscriptPage = 100

// Transcript reads a page of the conversation of the agent in a pane, as
// the person: the newest page, or the one after or before a cursor. See
// MissingGrant for a refusal.
func (m *Model) Transcript(session, window, after, before string) (Page, error) {
	params := map[string]any{"session": session, "window": window, "limit": TranscriptPage}
	if after != "" {
		params["after"] = after
	}
	if before != "" {
		params["before"] = before
	}
	var p Page
	err := m.r.CallHuman("agent-transcript", params, &p)
	return p, err
}

// TranscriptImage reads the bytes of an image in the conversation of the
// agent in a pane, as the person. id is the ID of the image's entry.
func (m *Model) TranscriptImage(session, window, id string) ([]byte, error) {
	var out struct {
		Data []byte `json:"data"`
	}
	err := m.r.CallHuman("agent-transcript", map[string]any{"session": session, "window": window, "image": id}, &out)
	return out.Data, err
}

// Grant is what a refusal over a link says is missing: the capabilities,
// and the config table on the refusing computer that grants them.
type Grant struct {
	Missing []string
	Table   string
}

// MissingGrant reads the Grant of a refusal. It is empty for any other
// error.
func MissingGrant(err error) Grant {
	ve, ok := errors.AsType[*dc.VerbCallError](err)
	if !ok || ve.Hint == nil {
		return Grant{}
	}
	return Grant{Missing: ve.Hint.Missing, Table: ve.Hint.Table}
}

// Conversation is an agent's conversation as far as a client has read it,
// the oldest entry first. It takes pages in any order the cursors allow and
// holds each entry once.
type Conversation struct {
	Entries []Entry

	cursor, older string
	loaded        bool
	at            map[string]int
	keys          map[string]string
	results       map[string]int
	calls         map[string][]string
	images        map[string][]int
	helpers       transcriptview.HelperLog
	lastTodos     string
	dirty         map[string]bool
	revision      uint64
	blocks        []Block
	turns         []transcriptview.Turn
	resting       bool
	built         bool
}

// Loaded reports whether the first page came.
func (c *Conversation) Loaded() bool { return c.loaded }

// Cursor is the after of the next read, empty before the first page.
func (c *Conversation) Cursor() string { return c.cursor }

// Older is the before of the page above, empty when there is none.
func (c *Conversation) Older() string { return c.older }

// Clear forgets everything, as when the computer refuses the conversation.
func (c *Conversation) Clear() { *c = Conversation{} }

// Take adds the newest page, or a page read after Cursor. It returns how
// many entries are new, 0 for the first page and for one that starts the
// list again.
func (c *Conversation) Take(p Page) int {
	if !c.loaded || p.Reset {
		c.restart(p)
		return 0
	}
	n := 0
	resultsOnly := c.built
	reindex := false
	for _, e := range p.Entries {
		resultsOnly = resultsOnly && e.Kind == transcriptview.KindToolResult && e.Diff == nil
		if i, ok := c.at[e.ID]; ok {
			old := c.Entries[i]
			resultsOnly = resultsOnly && old.Diff == nil
			c.invalidate(&old)
			if old.ToolID != e.ToolID || old.Kind != e.Kind || old.Image != nil || old.Helper != nil || e.Helper != nil {
				reindex = true
			}
			c.Entries[i] = e
			c.invalidate(&e)
			continue
		}
		c.at[e.ID] = len(c.Entries)
		c.Entries = append(c.Entries, e)
		c.register(len(c.Entries) - 1)
		c.invalidate(&c.Entries[len(c.Entries)-1])
		n++
	}
	if reindex {
		c.index()
	}
	if p.Cursor != "" {
		c.cursor = p.Cursor
	}
	if len(p.Entries) > 0 {
		c.turns = nil
		c.built = resultsOnly && !reindex
		if c.built {
			c.refreshResults()
		}
	}
	return n
}

// refreshResults updates only the affected steps when no block can change
// kind or position. Recheck failures in other blocks for a successful retry.
func (c *Conversation) refreshResults() {
	out := slices.Clone(c.blocks)
	for i := range out {
		b := &out[i]
		dirty := c.dirty[b.Key]
		if dirty {
			b.Steps = slices.Clone(b.Steps)
			for j := range b.Steps {
				s := &b.Steps[j]
				if r, ok := c.results[s.ToolID]; ok && c.dirty[c.Entries[r].ID] {
					*s = c.step(c.Entries[c.at[s.ID]])
				}
			}
		}
		if !dirty && b.Failure == "" {
			continue
		}
		failure := c.FailureWords(b)
		if dirty || b.Failure != failure {
			b.Failure = failure
			c.revision++
			b.Signature = b.signature(c.revision)
		}
	}
	clear(c.dirty)
	c.blocks = out
}

// TakeOlder adds a page read before Older.
func (c *Conversation) TakeOlder(p Page) {
	if !c.loaded || p.Reset {
		c.restart(p)
		return
	}
	seen := make(map[string]bool, len(p.Entries))
	above := make([]Entry, 0, len(p.Entries)+len(c.Entries))
	for _, e := range p.Entries {
		if _, held := c.at[e.ID]; held || seen[e.ID] {
			continue
		}
		seen[e.ID] = true
		above = append(above, e)
	}
	for i := range above {
		c.invalidate(&above[i])
	}
	c.Entries = append(above, c.Entries...)
	c.older = p.Older
	c.index()
}

func (c *Conversation) restart(p Page) {
	*c = Conversation{revision: c.revision, keys: map[string]string{}, dirty: map[string]bool{}, Entries: slices.Clone(p.Entries), cursor: p.Cursor, older: p.Older, loaded: true}
	c.index()
}

func (c *Conversation) index() {
	c.at = make(map[string]int, len(c.Entries))
	c.results = map[string]int{}
	c.calls = map[string][]string{}
	c.images = map[string][]int{}
	c.helpers = transcriptview.HelperLog{}
	c.lastTodos = ""
	for i := range c.Entries {
		c.at[c.Entries[i].ID] = i
		c.register(i)
	}
	c.built = false
	c.turns = nil
}

func (c *Conversation) register(i int) {
	e := &c.Entries[i]
	if e.Kind == transcriptview.KindTodos {
		c.dirty[c.lastTodos] = true
		c.lastTodos = e.ID
	}
	if e.Image != nil && e.Role == transcriptview.RoleTool && e.ToolID == "" && i > 0 {
		prev := &c.Entries[i-1]
		if prev.Kind == transcriptview.KindToolCall || prev.Kind == transcriptview.KindToolResult || prev.Image != nil && prev.Role == transcriptview.RoleTool {
			e.ToolID = prev.ToolID
		}
	}
	if owner := c.helpers.Record(e); owner != "" {
		for _, id := range c.calls[owner] {
			c.dirty[c.keys[id]] = true
		}
	}
	if e.ToolID == "" {
		return
	}
	switch {
	case e.Kind == transcriptview.KindToolCall:
		c.calls[e.ToolID] = append(c.calls[e.ToolID], e.ID)
	case e.Kind == transcriptview.KindToolResult:
		c.results[e.ToolID] = i
	case e.Image != nil && e.Role == transcriptview.RoleTool:
		c.images[e.ToolID] = append(c.images[e.ToolID], i)
	}
}

func (c *Conversation) invalidate(e *Entry) {
	c.dirty[e.ID] = true
	c.dirty[c.keys[e.ID]] = true
	for _, id := range c.calls[e.ToolID] {
		c.dirty[c.keys[id]] = true
	}
}

// Turns includes retries across blocks, such as a failed build followed by
// a file change and a successful build. Indices refer to Entries.
func (c *Conversation) Turns(resting bool) []transcriptview.Turn {
	if c.turns == nil || c.resting != resting {
		steps := make([]transcriptview.Step, len(c.Entries))
		for i := range c.Entries {
			e := &c.Entries[i]
			var result *Entry
			if j, ok := c.results[e.ToolID]; ok && e.Kind == transcriptview.KindToolCall {
				result = &c.Entries[j]
			}
			steps[i] = transcriptview.FoldStep(e, result)
		}
		c.turns = transcriptview.Turns(steps, resting)
		c.resting = resting
	}
	return c.turns
}

// FailureInfo returns the first diagnostic and whether a later step in the
// same turn fixed the failure, even if the retry is in another block.
func (c *Conversation) FailureInfo(s *Step) (line string, fixedLater bool) {
	if s.Status != transcriptview.StatusError {
		return "", false
	}
	if s.Result != nil {
		line = transcriptview.FailureLine(s.Result.Text)
	} else {
		line = transcriptview.FailureLine(s.Text)
	}
	at, ok := c.at[s.ID]
	if !ok {
		return line, false
	}
	turns := c.Turns(c.resting)
	i := sort.Search(len(turns), func(i int) bool { return turns[i].End > at })
	return line, i < len(turns) && turns[i].FixedLater(at)
}

// FailureWords counts the failures in a block and the retries that fixed them
// anywhere in the same turn.
func (c *Conversation) FailureWords(b *Block) string {
	failures := transcriptview.Turn{Failed: b.Failed()}
	if failures.Failed == 0 {
		return ""
	}
	turns := c.Turns(c.resting)
	start := c.at[b.Steps[0].ID]
	for _, turn := range turns {
		if start < turn.Start || start >= turn.End {
			continue
		}
		for i := range b.Steps {
			at := c.at[b.Steps[i].ID]
			if fixed, ok := turn.FixedBy[at]; ok {
				if failures.FixedBy == nil {
					failures.FixedBy = map[int]int{}
				}
				failures.FixedBy[at] = fixed
			}
		}
		break
	}
	return failures.FailureWords()
}

// BlockKind says how a block of a conversation shows.
type BlockKind int

// The block kinds.
const (
	// BlockPrompt is what the person wrote.
	BlockPrompt BlockKind = iota
	// BlockProse is the agent's text.
	BlockProse
	// BlockWork is a run of tool calls and thoughts, collapsed.
	BlockWork
	// BlockEdit is a run of edits, one summary for each file.
	BlockEdit
	// BlockPlan is a plan the agent proposes.
	BlockPlan
	// BlockTodos is the agent's task list as it stands.
	BlockTodos
	// BlockError is an error of the harness.
	BlockError
	// BlockStop marks where the person stopped the agent.
	BlockStop
	// BlockImage is an image the person sent, or one of a tool that
	// belongs to no step.
	BlockImage
	BlockCompact
	BlockLimit
	// BlockNote is what came in the person's place: mail of another agent, a
	// notice of the harness, the output of a command.
	BlockNote
)

// Step is one tool call or thought of a block, with the call's result.
type Step = transcriptview.WorkStep

// Block is one thing the conversation shows.
type Block struct {
	// Key names the block. It stays when older entries join the block from
	// above and new ones from below, so a list holds its place by it.
	Key       string
	Kind      BlockKind
	Signature uint64
	Failure   string
	// Entry is the entry of a block with one.
	Entry Entry
	// Steps are the calls of a BlockWork or a BlockEdit.
	Steps []Step
	// Images are the entries of the images that the tools of a BlockWork
	// or a BlockEdit gave back.
	Images []Entry
}

// Failed is how many steps ended with an error.
func (b *Block) Failed() int {
	n := 0
	for i := range b.Steps {
		if b.Steps[i].Status == transcriptview.StatusError {
			n++
		}
	}
	return n
}

// Running is the last step when it has not ended, else nil.
func (b *Block) Running() *Step {
	if n := len(b.Steps); n > 0 && b.Steps[n-1].Status == transcriptview.StatusRunning {
		return &b.Steps[n-1]
	}
	return nil
}

// Summary says what the steps did, such as "Ran 2 commands and read 3
// files".
func (b *Block) Summary() string {
	t := b.Turn()
	t.Failed, t.FixedBy = 0, nil
	return t.Summary()
}

// Turn links retries within the block. Its indices refer to Steps.
func (b *Block) Turn() transcriptview.Turn {
	steps := make([]transcriptview.Step, len(b.Steps))
	for i := range b.Steps {
		s := &b.Steps[i]
		steps[i] = transcriptview.FoldStep(&s.Entry, s.Result)
	}
	if len(steps) == 0 {
		return transcriptview.Turn{}
	}
	return transcriptview.Turns(steps, false)[0]
}

func (c *Conversation) step(e Entry) Step {
	var result *Entry
	if i, ok := c.results[e.ToolID]; ok {
		result = new(c.Entries[i])
	}
	s := Step{Entry: c.helpers.Apply(transcriptview.JoinResult(e, result)), Result: result}
	for _, i := range c.images[e.ToolID] {
		s.Images = append(s.Images, c.Entries[i])
	}
	return s
}

func (c *Conversation) blockAt(i int) (Block, bool) {
	e := &c.Entries[i]
	var kind BlockKind
	switch {
	case transcriptview.Interrupt(e.Role, e.Kind, e.Text):
		kind = BlockStop
	case e.Image != nil:
		if e.Role == transcriptview.RoleTool && len(c.calls[e.ToolID]) > 0 {
			return Block{}, false
		}
		kind = BlockImage
	case e.Kind == transcriptview.KindText && strings.TrimSpace(e.Text) == "":
		return Block{}, false
	case e.Kind == transcriptview.KindText && e.Role == transcriptview.RoleUser:
		kind = BlockPrompt
		if e.WrittenBy() != "" {
			kind = BlockNote
		}
	case e.Kind == transcriptview.KindText:
		kind = BlockProse
	case e.Kind == transcriptview.KindPlan:
		kind = BlockPlan
	case e.Kind == transcriptview.KindError:
		kind = BlockError
	case e.Kind == transcriptview.KindCompact:
		kind = BlockCompact
	case e.Kind == transcriptview.KindLimit:
		kind = BlockLimit
	case e.Kind == transcriptview.KindTodos && c.lastTodos == e.ID:
		kind = BlockTodos
	case e.Kind == transcriptview.KindThinking || e.Kind == transcriptview.KindToolCall:
		s := c.step(*e)
		kind = BlockWork
		if s.Diff != nil {
			kind = BlockEdit
		}
		return Block{Kind: kind, Steps: []Step{s}, Images: s.Images}, true
	default:
		return Block{}, false
	}
	return Block{Kind: kind, Entry: *e}, true
}

// Blocks reuses unchanged blocks by their first entry. New results, pictures
// and helper updates invalidate their call even on a different page.
func (c *Conversation) Blocks() []Block {
	if c.built {
		return c.blocks
	}
	if c.at == nil {
		if len(c.Entries) == 0 {
			return nil
		}
		c.dirty = map[string]bool{}
		c.keys = map[string]string{}
		c.index()
	}
	old := make(map[string]*Block, len(c.blocks))
	for i := range c.blocks {
		b := &c.blocks[i]
		if c.dirty[b.Key] {
			continue
		}
		if len(b.Steps) > 0 {
			old[b.Steps[0].ID] = b
		} else if b.Kind != BlockImage && b.Kind != BlockTodos {
			old[b.Key] = b
		}
	}
	capacity := len(c.blocks)
	if capacity == 0 {
		for i := range c.Entries {
			if e := &c.Entries[i]; e.Kind == transcriptview.KindText && strings.TrimSpace(e.Text) != "" {
				capacity++
			}
		}
	}
	out := make([]Block, 0, capacity)
	for i := 0; i < len(c.Entries); i++ {
		var b Block
		if held := old[c.Entries[i].ID]; held != nil {
			b = *held
			if len(b.Steps) > 0 {
				i = c.at[b.Steps[len(b.Steps)-1].ID]
			}
		} else {
			var ok bool
			if b, ok = c.blockAt(i); !ok {
				continue
			}
		}
		n := len(out)
		if n > 0 && len(b.Steps) > 0 && out[n-1].Kind == b.Kind {
			prev := &out[n-1]
			prev.Signature = 0
			prev.Steps = append(prev.Steps, b.Steps...)
			prev.Images = append(prev.Images, b.Images...)
			continue
		}
		out = append(out, b)
	}
	for i := range out {
		b := &out[i]
		if b.Signature == 0 || b.Failure != "" {
			if failure := c.FailureWords(b); failure != b.Failure {
				b.Failure = failure
				b.Signature = 0
			}
		}
		if b.Signature != 0 {
			continue
		}
		b.Key = b.Entry.ID
		if len(b.Steps) > 0 {
			b.Key = b.Steps[0].ID
			for j := range b.Steps {
				id := b.Steps[j].ID
				if c.keys[id] == id {
					b.Key = id
					break
				}
			}
			for j := range b.Steps {
				c.keys[b.Steps[j].ID] = b.Key
			}
		}
		c.revision++
		b.Signature = b.signature(c.revision)
	}
	clear(c.dirty)
	c.built, c.blocks = true, out
	return out
}

func (b *Block) signature(revision uint64) uint64 {
	h := revision
	entry := func(e *Entry) {
		for _, s := range []string{e.ID, e.Status} {
			for i := 0; i < len(s); i++ {
				h = (h ^ uint64(s[i])) * 1099511628211
			}
		}
		h = (h ^ uint64(len(e.Text)+len(e.Plan))) * 1099511628211
	}
	entry(&b.Entry)
	for i := range b.Steps {
		entry(&b.Steps[i].Entry)
		if r := b.Steps[i].Result; r != nil {
			entry(r)
		}
	}
	for i := range b.Images {
		entry(&b.Images[i])
	}
	return h
}
