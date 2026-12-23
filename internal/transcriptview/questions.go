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
)

const (
	questionMax   = 200
	questionChunk = 8 << 20
	saidMax       = 4 << 10
)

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
	// Said is the last thing that the agent said in the turn, or its end when
	// it is long. In an open turn it is not an answer.
	Said   string
	SaidAt int64

	worked, local, ended bool
	compacted            bool
	message, stage       string
	texts                []string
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
	opts.Enough = func(entries []Entry) bool { return enough(questionsOf(slices.Clone(entries))) }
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
	found := questionsOf(page.Entries)
	older, ok := parseCursor(page.Older, id)
	if !ok || len(found) > 0 {
		return found, !ok, nil
	}
	asked, at, err := r.questionBefore(older.off)
	if err != nil {
		return nil, false, err
	}
	if asked == nil {
		return questionsOf(append([]Entry{{Role: RoleUser, Kind: kindUnknown}}, page.Entries...)), at == 0, nil
	}
	before, err := r.back(cursorPos{off: at}, id, false)
	if err != nil {
		return nil, false, err
	}
	return questionsOf(slices.Concat(before.Entries, asked, page.Entries)), before.Older == "", nil
}

type questionMark struct {
	has string
	not string
}

var questionMarks = map[string]questionMark{
	FormatClaude:      {has: `"type":"user"`, not: `"type":"tool_result"`},
	FormatCodex:       {has: `"role":"user"`},
	FormatAntigravity: {has: `USER_INPUT`},
}

func (r *reader) questionBefore(end int64) (asked []Entry, at int64, err error) {
	mark := questionMarks[r.opts.Format]
	var rest []byte
	for end > 0 {
		start := max(end-questionChunk, 0)
		buf := make([]byte, end-start, end-start+int64(len(rest)))
		if _, err := r.src.ReadAt(buf, start); err != nil && !errors.Is(err, io.EOF) {
			return nil, 0, err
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
			line := buf[from:stop]
			if len(line) <= lineMax && bytes.Contains(line, []byte(mark.has)) && (mark.not == "" || !bytes.Contains(line, []byte(mark.not))) {
				entries := r.decode(line, start+int64(from), decodeBounds{})
				for i := range entries {
					r.finish(&entries[i])
				}
				if len(questionsOf(slices.Clone(entries))) > 0 {
					clear(buf)
					return entries, start + int64(from), nil
				}
			}
			stop = from
		}
		rest = slices.Clone(buf[:first])
		clear(buf)
		if len(rest) > lineMax {
			return nil, start, nil
		}
		end = start
	}
	return nil, 0, nil
}

func questionsOf(entries []Entry) []Question {
	var out []Question
	var cur *Question
	flush := func(end string) {
		if cur == nil {
			return
		}
		cur.settle(end)
		if cur.worked || cur.End == EndStopped || !cur.local {
			out = append(out, *cur)
		}
		cur = nil
	}
	for i := range entries {
		e := &entries[i]
		if e.Kind == kindUnknown {
			cur = &Question{local: true}
			continue
		}
		if e.Role == RoleUser && e.Kind == KindText {
			text, local, skip := questionLine(e.said())
			if skip {
				continue
			}
			key := cmp.Or(e.Key, e.ID)
			again := cur != nil && cur.compacted && cur.Text == text && !cur.answered()
			if again || cur != nil && !cur.worked && cur.End == "" && !cur.local && !cur.compacted {
				if !slices.Contains(cur.Keys, key) {
					cur.Keys = append(cur.Keys, key)
					if !again {
						cur.Text += " / " + text
					}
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
			if !cur.answered() && cur.End == "" {
				cur.compacted, cur.EndedAt = true, e.At
			}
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

var (
	tagLine    = lazyre.New(`^<[/\\]{0,2}[A-Za-z_][^<>]*>$`)
	fieldLine  = lazyre.New(`^<([A-Za-z_][\w-]*)>([^<>]*)</([A-Za-z_][\w-]*)>$`)
	reminder   = lazyre.New(`(?s)<system-reminder>.*?</system-reminder>`)
	mailSender = lazyre.New(`^#\d+ from (?:your lead )?(?:pane )?(?:"([^"]+)"|(.+?))(?: \([^)]*\))?$`)
)

func questionLine(s string) (line string, local, skip bool) {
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
	line = cmp.Or(firstSaid(s), oneLine(s))
	if head := []rune(line); len(head) > questionMax {
		line = string(head[:questionMax]) + "..."
	}
	return line, local, false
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
		if e.raw == nil {
			q.Said, _ = oneline.KeepEnd(strings.TrimSpace(e.Text), saidMax)
			q.SaidAt = e.At
		}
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
	case end != "" && q.compacted:
		q.End = EndCompacted
	default:
		q.End = end
	}
	if q.End != EndAnswered {
		q.CutFront = 0
	}
}
