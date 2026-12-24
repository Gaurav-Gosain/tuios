package appui

import (
	"errors"
	"slices"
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
	blocks        []Block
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
	for _, e := range p.Entries {
		if i, ok := c.at[e.ID]; ok {
			c.Entries[i] = e
			continue
		}
		c.at[e.ID] = len(c.Entries)
		c.Entries = append(c.Entries, e)
		n++
	}
	if p.Cursor != "" {
		c.cursor = p.Cursor
	}
	c.built = false
	return n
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
	c.Entries = append(above, c.Entries...)
	c.older = p.Older
	c.index()
}

func (c *Conversation) restart(p Page) {
	*c = Conversation{Entries: slices.Clone(p.Entries), cursor: p.Cursor, older: p.Older, loaded: true}
	c.index()
}

func (c *Conversation) index() {
	c.at = make(map[string]int, len(c.Entries))
	for i := range c.Entries {
		c.at[c.Entries[i].ID] = i
	}
	c.built = false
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
)

// Step is one tool call or thought of a block, with the call's result.
type Step struct {
	Entry
	// Result is what the tool returned, nil while it runs.
	Result *Entry
}

// Block is one thing the conversation shows.
type Block struct {
	// Key names the block. It stays when older entries join the block from
	// above and new ones from below, so a list holds its place by it.
	Key  string
	Kind BlockKind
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
	var t transcriptview.Turn
	for i := range b.Steps {
		s := &b.Steps[i]
		if s.Kind == transcriptview.KindThinking {
			t.Thoughts++
			continue
		}
		t.Counts[transcriptview.ToolAction(s.Tool, s.Diff != nil)]++
	}
	return t.Summary()
}

// Blocks is the conversation as it shows. The slice is kept until the
// entries change.
func (c *Conversation) Blocks() []Block {
	if c.built {
		return c.blocks
	}
	c.built = true
	results := map[string]*Entry{}
	lastTodos := -1
	for i := range c.Entries {
		e := &c.Entries[i]
		switch {
		case e.Kind == transcriptview.KindToolResult && e.ToolID != "":
			results[e.ToolID] = e
		case e.Kind == transcriptview.KindTodos:
			lastTodos = i
		}
	}
	var out []Block
	var ids [][]string
	add := func(k BlockKind, e Entry) {
		out = append(out, Block{Kind: k, Entry: e})
		ids = append(ids, []string{e.ID})
	}
	step := func(k BlockKind, s Step) {
		if n := len(out); n > 0 && out[n-1].Kind == k {
			out[n-1].Steps = append(out[n-1].Steps, s)
			ids[n-1] = append(ids[n-1], s.ID)
			return
		}
		out = append(out, Block{Kind: k, Steps: []Step{s}})
		ids = append(ids, []string{s.ID})
	}
	for i := range c.Entries {
		e := c.Entries[i]
		switch {
		case transcriptview.Interrupt(e.Role, e.Kind, e.Text):
			add(BlockStop, e)
		case e.Image != nil:
			if n := len(out); e.Role != transcriptview.RoleUser && n > 0 && (out[n-1].Kind == BlockWork || out[n-1].Kind == BlockEdit) {
				out[n-1].Images = append(out[n-1].Images, e)
				ids[n-1] = append(ids[n-1], e.ID)
				continue
			}
			add(BlockImage, e)
		case e.Kind == transcriptview.KindText && strings.TrimSpace(e.Text) == "":
		case e.Kind == transcriptview.KindText && e.Role == transcriptview.RoleUser:
			add(BlockPrompt, e)
		case e.Kind == transcriptview.KindText:
			add(BlockProse, e)
		case e.Kind == transcriptview.KindPlan:
			add(BlockPlan, e)
		case e.Kind == transcriptview.KindError:
			add(BlockError, e)
		case e.Kind == transcriptview.KindTodos:
			if i == lastTodos {
				add(BlockTodos, e)
			}
		case e.Kind == transcriptview.KindThinking:
			step(BlockWork, Step{Entry: e})
		case e.Kind == transcriptview.KindToolCall:
			s := Step{Entry: e, Result: results[e.ToolID]}
			if r := s.Result; r != nil {
				if s.Status == transcriptview.StatusRunning && r.Status != "" {
					s.Status = r.Status
				}
				if r.Diff != nil {
					s.Diff = r.Diff
				}
			}
			k := BlockWork
			if s.Diff != nil {
				k = BlockEdit
			}
			step(k, s)
		}
	}
	keys := make(map[string]string, len(c.keys))
	used := make(map[string]bool, len(out))
	for i := range out {
		key := ""
		for _, id := range ids[i] {
			if k := c.keys[id]; k != "" && !used[k] {
				key = k
				break
			}
		}
		if key == "" {
			key = ids[i][0]
		}
		used[key] = true
		out[i].Key = key
		for _, id := range ids[i] {
			keys[id] = key
		}
	}
	c.keys, c.blocks = keys, out
	return out
}
