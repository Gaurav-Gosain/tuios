package transcriptview

import (
	"bytes"
	"cmp"
	"errors"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/lazyre"
	"github.com/Gaurav-Gosain/tuios/internal/oneline"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
	"github.com/Gaurav-Gosain/tuios/internal/transcript"
)

// How the turn of a Question ended.
const (
	// EndAnswered is a turn with a final message.
	EndAnswered = "answered"
	// EndStopped is a turn that a person stopped.
	EndStopped = "stopped"
	// EndCompacted is a turn that a compaction of the conversation broke off,
	// with no final message after it.
	EndCompacted = "compacted"
	// EndFailed is a turn that ended on a failed request.
	EndFailed = "failed"
	// EndNoMessage is a turn that ended without a final message.
	EndNoMessage = "no-message"
	// EndLength is a turn whose last message the length limit cut off.
	EndLength = "length"
	// EndUnsure is a turn whose end the record does not hold.
	EndUnsure = "not-sure"
)

const (
	questionMax   = 200
	questionChunk = 8 << 20
	saidMax       = 4 << 10
)

// Question is one turn of a conversation: what started it and how it ended, as
// the record of the conversation says it. A turn that ended is closed: nothing
// that comes later changes it.
type Question struct {
	// Key is the id of the question in the record. Keys has every one when the
	// agent took several questions in one turn.
	Key  string
	Keys []string
	// Asks has the prompts of the turn, whole, in the order of the record.
	Asks []Ask
	// Text is the first line of the question. For a turn that Started names, it
	// is the last question before it.
	Text string
	// Started says what started the turn when no person and no mail did.
	Started string
	// Unsure is a turn whose start tuios could not read. Continued is one that
	// went on after a compaction.
	Unsure, Continued bool
	// AskedAt and EndedAt are in unix milliseconds, 0 when the record has none.
	AskedAt, EndedAt int64
	// End is how the turn ended, empty while it is open. Detail is what the
	// harness said about a turn that did not end with an answer.
	End    string
	Detail string
	// Earlier holds the agent messages before the last one, in record order.
	Earlier []string
	// Answer is the final message. CutFront is how many characters of a very
	// long one are left out before it.
	Answer   string
	CutFront int
	// Said is the last thing that the agent said in the turn, or its end when
	// it is long. In an open turn it is not an answer.
	Said   string
	SaidAt int64

	worked, local, ended   bool
	recorded, front        bool
	message, stage, record string
	texts                  []string
	beforeSaid             int
}

// Ask is one prompt that went into a turn. Cut is a prompt with its end left
// out.
type Ask struct {
	Key    string
	Offset int64
	Text   string
	At     int64
	Cut    bool
}

// ReadQuestions reads the newest questions of the conversation at path, oldest
// first. It reads back until enough says that it has what the caller needs, or
// to the bound of one read, and then whole is false. When a turn is longer than
// that bound, it looks further back for the question alone. A turn whose
// question is not found has no Key and no Text.
func ReadQuestions(path string, opts Options, enough func([]Question) bool) (questions []Question, whole bool, err error) {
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
	opts.Enough = func(entries []Entry) bool {
		return enough(sortx.DeleteFunc(questionsOf(entries, opts.Format), func(q Question) bool {
			return q.front || q.Unsure || q.Started != "" && q.Text == ""
		}))
	}
	r := &reader{src: f, size: info.Size(), opts: opts, fm: fm, lcsLeft: LCSCellsPerCall}
	defer r.zero()
	return r.questions()
}

func (r *reader) questions() ([]Question, bool, error) {
	id := "q"
	page, err := r.newest(id)
	if err != nil {
		return nil, false, err
	}
	found := questionsOf(page.Entries, r.opts.Format)
	older, ok := parseCursor(page.Older, id)
	if !ok {
		return found, true, nil
	}
	if len(found) > 0 {
		found[0].Unsure = found[0].Unsure || found[0].front
		if found[0].Started == "" || found[0].Text != "" {
			return found, false, nil
		}
	}
	seen, asked, at, err := r.questionBefore(older.off)
	if err != nil {
		return nil, false, err
	}
	switch {
	case len(found) > 0:
		for i := 0; i < len(found) && found[i].Started != "" && found[i].Text == ""; i++ {
			found[i].Text = asked
		}
		return found, false, nil
	case asked == "":
		return questionsOf(append([]Entry{{Role: RoleUser, Kind: kindUnknown}}, page.Entries...), r.opts.Format), at == 0, nil
	}
	before, err := r.back(cursorPos{off: at}, id, false)
	if err != nil {
		return nil, false, err
	}
	return questionsOf(slices.Concat(before.Entries, seen, page.Entries), r.opts.Format), before.Older == "", nil
}

type questionMark struct {
	has  string
	not  string
	ends []string
}

var questionMarks = map[string]questionMark{
	FormatClaude:      {has: `"type":"user"`, not: `"type":"tool_result"`, ends: []string{`"stop_reason":"end_turn"`, `"turn_duration"`}},
	FormatCodex:       {has: `"role":"user"`, ends: []string{`"task_started"`, `"task_complete"`, `"turn_aborted"`}},
	FormatAntigravity: {has: `USER_INPUT`, ends: []string{`PLANNER_RESPONSE`, `SYSTEM_MESSAGE`}},
}

func (m questionMark) asks(line []byte) bool {
	return bytes.Contains(line, []byte(m.has)) && (m.not == "" || !bytes.Contains(line, []byte(m.not)))
}

func (m questionMark) marks(line []byte) bool {
	return m.asks(line) || slices.ContainsFunc(m.ends, func(s string) bool { return bytes.Contains(line, []byte(s)) })
}

func (r *reader) questionBefore(end int64) (seen []Entry, asked string, at int64, err error) {
	mark := questionMarks[r.opts.Format]
	var rest []byte
	var lines [][]Entry
	for end > 0 {
		start := max(end-questionChunk, 0)
		buf := make([]byte, end-start, end-start+int64(len(rest)))
		if _, err := r.src.ReadAt(buf, start); err != nil && !errors.Is(err, io.EOF) {
			return nil, "", 0, err
		}
		buf = append(buf, rest...)
		first := 0
		if start > 0 {
			if first = bytes.IndexByte(buf, '\n') + 1; first == 0 {
				first = len(buf)
			}
		}
		for stop := len(buf); stop > first; {
			from := bytes.LastIndexByte(buf[:stop-1], '\n') + 1
			if line := buf[from:stop]; mark.marks(line) {
				entries := r.decode(line, start+int64(from), decodeBounds{})
				for i := range entries {
					r.finish(&entries[i])
				}
				lines = append(lines, entries)
				if qs := questionsOf(entries, ""); len(qs) > 0 && !qs[0].Unsure {
					clear(buf)
					slices.Reverse(lines)
					return slices.Concat(lines...), qs[0].Text, start + int64(from), nil
				}
			}
			stop = from
		}
		rest = slices.Clone(buf[:first])
		clear(buf)
		if len(rest) > lineMax {
			return nil, "", start, nil
		}
		end = start
	}
	return nil, "", 0, nil
}

const (
	byTask    = "a background task"
	byHook    = "a hook"
	bySystem  = "a system message"
	byHarness = "the harness"
)

type turnReader struct {
	task        *Entry
	out         []Question
	cur         *Question
	start       *Entry
	asked       string
	askedUnsure bool
	recorded    bool
	gap         bool
}

func questionsOf(entries []Entry, format string) []Question {
	t := turnReader{recorded: format == FormatCodex}
	for i := range entries {
		t.add(&entries[i], i == 0)
	}
	t.flush("")
	return t.out
}

func (t *turnReader) flush(end string) {
	q := t.cur
	if q == nil {
		return
	}
	t.cur = nil
	if t.recorded && t.task == nil {
		q.Unsure = true
		if q.End != EndStopped {
			q.End = EndUnsure
		}
	}
	q.settle(end)
	if q.Unsure && q.Started != "" {
		q.Started, q.Text = "", ""
	}
	if q.Started != "" {
		q.Unsure = t.askedUnsure
	} else if !q.local {
		t.asked, t.askedUnsure = q.Text, q.Unsure
	}
	if q.worked || q.End == EndStopped || q.End == EndFailed || !q.local {
		t.out = append(t.out, *q)
	}
}

func (t *turnReader) open(e *Entry) bool { return t.cur != nil && !t.cur.closed(e) }

func (t *turnReader) add(e *Entry, first bool) {
	if t.task != nil && e.Kind != kindTaskStart && e.turnID != "" && e.turnID != t.task.turnID {
		return
	}
	switch e.Kind {
	case kindUnknown:
		t.cur = &Question{local: true, Unsure: true, recorded: t.recorded}
	case kindGap:
		t.flush(EndUnsure)
		t.start, t.gap = nil, true
	case kindTaskStart:
		t.flush(EndNoMessage)
		t.task = e
		key := cmp.Or(e.Key, e.ID)
		t.cur = &Question{Key: key, Keys: []string{key}, Started: byHarness, Text: t.asked, AskedAt: e.At, local: true, recorded: true}
		t.start, t.gap = nil, false
	case kindHarness:
		if !t.open(e) {
			t.start = e
		}
	case kindCompact:
		if t.open(e) {
			t.cur.Continued, t.cur.EndedAt = true, e.At
		}
	case kindTurnEnd, kindTaskEnd:
		if e.Kind == kindTaskEnd && (t.task == nil || e.turnID == "") {
			return
		}
		if t.cur != nil && !t.cur.ended && t.cur.End == "" {
			if e.Kind == kindTaskEnd && e.said() != "" {
				if e.Stage == StageFinal && strings.TrimSpace(e.said()) == strings.Join(t.cur.texts, "\n\n") {
					t.cur.texts = nil
				}
				message := *e
				message.Kind = KindText
				t.cur.take(&message)
			}
			t.cur.ended, t.cur.EndedAt = true, cmp.Or(e.At, t.cur.EndedAt)
		}
	case KindInterrupt:
		if t.start != nil {
			t.work(e)
		}
		if t.open(e) || t.task != nil && t.cur != nil && t.cur.ended {
			t.cur.End, t.cur.Detail, t.cur.EndedAt = EndStopped, e.Text, e.At
		}
	case KindToolCall, KindTodos, KindPlan, KindError:
		t.work(e)
	case KindText:
		if strings.TrimSpace(e.said()) == "" {
			return
		}
		switch e.Role {
		case RoleUser:
			t.ask(e, first)
		case RoleAssistant:
			t.work(e)
		}
	}
}

func (t *turnReader) ask(e *Entry, first bool) {
	if strings.HasPrefix(strings.TrimSpace(e.said()), "<task-notification>") {
		if !t.open(e) {
			t.start = &Entry{ID: e.ID, Key: e.Key, At: e.At, Text: byTask}
		}
		return
	}
	said, local, skip := askedText(e.said())
	if skip {
		return
	}
	text, one := questionLine(said), Ask{Key: e.Key, Offset: e.rec.off, Text: said, At: e.At, Cut: e.Truncated || e.raw != nil && e.raw.textCut}
	key := cmp.Or(e.Key, e.ID)
	t.start, t.gap = nil, false
	if q := t.cur; t.open(e) {
		again := q.Continued && q.Text == text
		if e.Message == q.record || again || t.task != nil || e.Stage == stageQueued || !q.worked && !q.local && !q.Continued {
			q.join(e, key, text, again, one)
			return
		}
	}
	t.flush(EndNoMessage)
	t.task = nil
	t.cur = &Question{Key: key, Keys: []string{key}, Asks: []Ask{one}, Text: text, AskedAt: e.At, local: local, recorded: t.recorded, front: first || t.recorded, record: e.Message, Unsure: e.Stage == stageQueued}
}

func (q *Question) join(e *Entry, key, text string, again bool, one Ask) {
	same := e.Message == q.record && len(q.Asks) > 0
	if same {
		last := &q.Asks[len(q.Asks)-1]
		last.Text, last.Cut = last.Text+"\n"+one.Text, last.Cut || one.Cut
	} else {
		q.Asks = append(q.Asks, one)
	}
	switch {
	case e.Message == q.record:
		if front, ok := strings.CutSuffix(q.Text, "[image]"); ok {
			q.Text = front + text
		}
		return
	case q.Started != "" || q.Key == "":
		q.Key, q.Text, q.Started, q.local = key, text, "", false
		q.Keys = sortx.Insert(q.Keys, 0, key)
	case !slices.Contains(q.Keys, key):
		q.Keys = append(q.Keys, key)
		if !again {
			q.Text += " / " + text
		}
	}
	q.record = e.Message
}

func (t *turnReader) work(e *Entry) {
	if t.task != nil && t.cur != nil && !t.open(e) {
		return
	}
	if !t.open(e) {
		if t.cur == nil && t.start == nil && !t.gap {
			return
		}
		t.flush(EndNoMessage)
		start := t.start
		if start == nil {
			start = &Entry{ID: e.ID, At: e.At, Text: byHarness}
		}
		key := cmp.Or(start.Key, start.ID)
		t.cur = &Question{Key: key, Keys: []string{key}, Started: start.Text, Text: t.asked, AskedAt: start.At, Unsure: t.gap, local: true, recorded: t.recorded}
		t.start, t.gap = nil, false
	}
	t.cur.take(e)
}

func (e *Entry) said() string {
	if e.raw != nil {
		return e.raw.text
	}
	return e.Text
}

var (
	tagLine    = lazyre.New(`^<[/\\]{0,2}[A-Za-z_][^<>]*>$`)
	fieldLine  = lazyre.New(`^<([A-Za-z_][\w-]*)>([^<>]*)</([A-Za-z_][\w-]*)>$`)
	reminder   = lazyre.New(`(?s)<system-reminder>.*?</system-reminder>`)
	mailSender = lazyre.New(`^#\d+ from (?:your lead )?(?:pane )?(?:"([^"]+)"|(.+?))(?: \([^)]*\))?$`)
)

func askedText(s string) (text string, local, skip bool) {
	s = strings.TrimSpace(reminder().ReplaceAllString(s, ""))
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
	return s, local, false
}

func questionLine(s string) string {
	line := cmp.Or(firstSaid(s), oneLine(s))
	if head := []rune(line); len(head) > questionMax {
		line = string(head[:questionMax]) + "..."
	}
	return line
}

func firstSaid(s string) string {
	mail, sender, field := false, "", ""
	for l := range strings.SplitSeq(s, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || tagLine().MatchString(l) {
			continue
		}
		if m := fieldLine().FindStringSubmatch(l); m != nil && m[1] == m[3] {
			if m[1] == "summary" {
				return m[2]
			}
			field = cmp.Or(field, m[2])
			continue
		}
		if !mail {
			if mail = strings.HasPrefix(l, "You have ") && strings.Contains(l, " unread tuios message") && !strings.Contains(l, "with: "); mail {
				continue
			}
			return l
		}
		if m := mailSender().FindStringSubmatch(l); m != nil && sender == "" {
			sender = cmp.Or(m[1], m[2])
		} else if said, ok := strings.CutPrefix(l, "│"); ok && sender != "" && strings.TrimSpace(said) != "" {
			return "mail from " + sender + ": " + strings.TrimSpace(said)
		}
	}
	if sender != "" {
		return "mail from " + sender
	}
	return field
}

func (q *Question) take(e *Entry) {
	q.EndedAt = cmp.Or(e.At, q.EndedAt)
	if e.Kind != KindText {
		q.work()
		if e.Kind == KindError {
			q.stage, q.Detail = StageFailed, e.said()
		}
		return
	}
	if e.Stage == StageProgress || e.Stage == StageFailed || e.Message != q.message {
		q.work()
	}
	q.worked, q.stage, q.message = true, e.Stage, e.Message
	if e.raw == nil {
		q.Said, _ = oneline.KeepEnd(strings.TrimSpace(e.Text), saidMax)
		q.SaidAt = e.At
		q.beforeSaid = len(q.Earlier)
	}
	switch e.Stage {
	case StageFailed:
		q.Detail = e.said()
	case StageProgress:
		if e.raw == nil {
			q.Earlier = append(q.Earlier, strings.TrimSpace(e.Text))
		}
	default:
		q.texts = append(q.texts, strings.TrimSpace(e.said()))
		q.CutFront += e.CutFront
	}
}

func (q *Question) work() {
	if len(q.texts) > 0 {
		q.Earlier = append(q.Earlier, strings.Join(q.texts, "\n\n"))
	}
	q.worked, q.Detail = true, ""
	q.texts, q.CutFront, q.message, q.stage = nil, 0, "", ""
}

func (q *Question) closed(e *Entry) bool {
	return q.ended || q.End != "" || !q.recorded && q.answered() && e.Message != q.message
}

func (q *Question) answered() bool {
	return len(q.texts) > 0 && q.stage != stageLength && (q.ended || q.stage == StageFinal && !q.recorded)
}

func (q *Question) settle(end string) {
	last := end != "" || q.ended || !q.recorded
	switch {
	case q.End != "":
	case q.answered(), len(q.texts) > 0 && end == EndNoMessage && !q.recorded && q.stage == "":
		q.End, q.Answer = EndAnswered, strings.Join(q.texts, "\n\n")
	case q.stage == stageLength && last:
		q.End = EndLength
	case q.stage == StageFailed && last:
		q.End = EndFailed
	case q.ended:
		q.End = EndNoMessage
	case q.recorded && end != "":
		q.End = EndUnsure
	case q.Continued && end == EndNoMessage:
		q.End = EndCompacted
	default:
		q.End = end
	}
	if q.End != EndAnswered {
		q.CutFront = 0
		q.Earlier = q.Earlier[:q.beforeSaid]
	}
	left := LongTextMax
	for i := len(q.Earlier) - 1; i >= 0; i-- {
		left -= len(q.Earlier[i]) + 1
		if left < 0 {
			tail, _ := oneline.KeepEnd(q.Earlier[i], max(0, left+len(q.Earlier[i])+1))
			q.Earlier = append([]string{"[Earlier text omitted.]" + strings.Clone(tail)}, q.Earlier[i+1:]...)
			break
		}
	}
}
