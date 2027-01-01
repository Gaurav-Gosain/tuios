package transcriptview

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"slices"
	"sync"
	"unsafe"

	"github.com/Gaurav-Gosain/tuios/internal/sortx"
	"github.com/Gaurav-Gosain/tuios/internal/transcript"
)

const conversationTail = 4 << 10

func (e *Entry) silent() bool { return e.Kind == KindToolResult || e.Kind == KindThinking }

func (e *Entry) mark() Entry {
	switch e.Kind {
	case KindToolResult, KindThinking, KindToolCall, KindTodos, KindPlan:
		return Entry{ID: e.ID, At: e.At, Role: e.Role, Kind: e.Kind, Message: e.Message, turnID: e.turnID}
	}
	return *e
}

// Conversation reads the newest questions of one conversation file and keeps
// what it decoded. The file only grows, so the next read decodes the new lines
// alone. A file that changed in another way is read again. The zero value is
// ready, and all calls may come from several goroutines.
type Conversation struct {
	mu      sync.Mutex
	path    string
	format  string
	info    os.FileInfo
	tail    [sha256.Size]byte
	start   int64
	end     int64
	entries []Entry
	older   int64
	bound   bool
	looked  *olderQuestion
}

type olderQuestion struct {
	seen   []Entry
	before []Entry
	asked  string
	at     int64
	whole  bool
}

// Read is ReadQuestions for a conversation that is read again and again.
func (c *Conversation) Read(path string, opts Options, enough func([]Question) bool) (questions []Question, whole bool, err error) {
	fm, ok := lookupFormat(opts.Format)
	if !ok || questionMarks[opts.Format].has == "" {
		return nil, false, ErrFormat
	}
	f, err := transcript.OpenRegular(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, false, ErrNoFile
		}
		return nil, false, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, false, err
	}
	opts.Limit, opts.MaxBytes, opts.LongText, opts.marks = tailMax, scanMax, true, true
	has := func(entries []Entry) bool {
		return enough(sortx.DeleteFunc(questionsOf(entries, opts.Format), func(q Question) bool {
			return q.front || q.Unsure || q.Started != "" && q.Text == ""
		}))
	}
	opts.Enough = has
	r := &reader{src: f, size: info.Size(), opts: opts, fm: fm, lcsLeft: LCSCellsPerCall}
	defer r.zero()

	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.follow(r, path, info) || !c.bound && !has(c.entries) {
		if err := c.load(r, path, info); err != nil {
			c.info = nil
			return nil, false, err
		}
	}
	questions, whole, err = c.questions(r)
	if err != nil {
		c.info = nil
	}
	return questions, whole, err
}

// Bytes is about how much memory the conversation holds.
func (c *Conversation) Bytes() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	entries := [][]Entry{c.entries}
	if c.looked != nil {
		entries = append(entries, c.looked.seen, c.looked.before)
	}
	n := int64(0)
	for _, list := range entries {
		n += int64(cap(list)) * int64(unsafe.Sizeof(Entry{}))
		for i := range list {
			e := &list[i]
			n += int64(len(e.ID) + len(e.Text) + len(e.Message) + len(e.Key) + len(e.turnID))
		}
	}
	return n
}

func (c *Conversation) load(r *reader, path string, info os.FileInfo) error {
	page, err := r.newest("q")
	if err != nil {
		return err
	}
	at, ok := parseCursor(page.Cursor, "q")
	if !ok {
		return ErrFormat
	}
	c.path, c.format, c.info, c.end, c.looked = path, r.opts.Format, info, at.off, nil
	c.entries, c.start, c.older = slices.Clip(page.Entries), 0, 0
	if older, ok := parseCursor(page.Older, "q"); ok {
		c.start, c.older = older.off, older.off
	}
	c.bound = c.older == 0 || info.Size()-c.start > scanMax/2 || len(c.entries) >= tailMax
	buf := make([]byte, c.end-max(c.end-conversationTail, 0))
	if _, err := r.src.ReadAt(buf, c.end-int64(len(buf))); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	c.tail = sha256.Sum256(buf)
	clear(buf)
	return nil
}

func (c *Conversation) follow(r *reader, path string, info os.FileInfo) bool {
	size := info.Size()
	if c.info == nil || c.path != path || c.format != r.opts.Format || !os.SameFile(c.info, info) || size-c.start > 2*scanMax {
		return false
	}
	switch before := c.info.Size(); {
	case size == before && (!info.ModTime().Equal(c.info.ModTime()) || fileCtimeNano(info) != fileCtimeNano(c.info)), size < before, size-c.end > scanMax:
		return false
	}
	head := min(c.end, conversationTail)
	buf, err := r.readAt(c.end-head, size)
	if err != nil || int64(len(buf)) < head || sha256.Sum256(buf[:head]) != c.tail {
		return false
	}
	lines := buf[head:]
	lines = lines[:bytes.LastIndexByte(lines, '\n')+1]
	added := r.decode(lines, c.end, decodeBounds{})
	for i := range added {
		r.finish(&added[i])
	}
	c.entries = append(c.entries, added...)
	c.end += int64(len(lines))
	whole := buf[:head+int64(len(lines))]
	c.tail = sha256.Sum256(whole[max(0, len(whole)-conversationTail):])
	c.info = info
	return true
}

func (c *Conversation) questions(r *reader) ([]Question, bool, error) {
	format := r.opts.Format
	found := questionsOf(c.entries, format)
	if c.older == 0 {
		return found, true, nil
	}
	if len(found) > 0 {
		found[0].Unsure = found[0].Unsure || found[0].front
		if found[0].Started == "" || found[0].Text != "" {
			return found, false, nil
		}
	}
	if c.looked == nil {
		q := &olderQuestion{}
		var err error
		if q.seen, q.asked, q.at, err = r.questionBefore(c.older); err != nil {
			return nil, false, err
		}
		c.looked = q
	}
	q := c.looked
	switch {
	case len(found) > 0:
		for i := 0; i < len(found) && found[i].Started != "" && found[i].Text == ""; i++ {
			found[i].Text = q.asked
		}
		return found, false, nil
	case q.asked == "":
		return questionsOf(append([]Entry{{Role: RoleUser, Kind: kindUnknown}}, c.entries...), format), q.at == 0, nil
	}
	if q.before == nil {
		page, err := r.back(cursorPos{off: q.at}, "q", false)
		if err != nil {
			return nil, false, err
		}
		q.before, q.whole = append([]Entry{}, page.Entries...), page.Older == ""
	}
	return questionsOf(slices.Concat(q.before, q.seen, c.entries), format), q.whole, nil
}
