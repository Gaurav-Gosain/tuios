package session

import (
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

const askTranscriptEntries = 200

const askTranscriptWait = 2 * time.Second

const askLateJoinTimeSlack = 2 * time.Second

func (d *Daemon) transcriptOptions(sess *Session, window string) (string, transcriptview.Options, bool) {
	reg := d.agentMatcher.registry
	path, harnessID, format, session, leaf, joined := sess.transcriptViewOf(window)
	if !joined || reg == nil {
		return "", transcriptview.Options{}, false
	}
	if tr := reg.TranscriptFor(harnessID); tr == nil || tr.Reader != format || !transcriptview.Known(format) {
		return "", transcriptview.Options{}, false
	}
	return path, transcriptview.Options{
		Clean:      transcriptText,
		CleanLines: maskSecretLines,
		Format:     format,
		Session:    session,
		Leaf:       leaf,
	}, true
}

type askMark struct {
	joined bool
	cursor string
	last   string
}

func (d *Daemon) askTranscriptMark(sess *Session, window string) askMark {
	path, opts, ok := d.transcriptOptions(sess, window)
	if !ok {
		return askMark{}
	}
	opts.Limit = 1
	page, err := transcriptview.Read(path, opts)
	if err == nil && len(page.Entries) == 0 {
		opts.Limit = askTranscriptEntries
		page, err = transcriptview.Read(path, opts)
	}
	if err != nil || len(page.Entries) == 0 {
		return askMark{joined: true}
	}
	return askMark{joined: true, cursor: page.Cursor, last: page.Entries[len(page.Entries)-1].ID}
}

func (d *Daemon) askTranscriptReply(sess *Session, window string, mark askMark, submittedAt time.Time, question string) (string, bool) {
	if !mark.joined {
		if _, _, ok := d.transcriptOptions(sess, window); !ok {
			return "", false
		}
	}
	deadline := time.Now().Add(askTranscriptWait)
	for {
		if text, ok := d.readAskReply(sess, window, mark, submittedAt, question); ok {
			return text, true
		}
		if time.Now().After(deadline) || d.ctx.Err() != nil {
			return "", false
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func (d *Daemon) readAskReply(sess *Session, window string, mark askMark, submittedAt time.Time, question string) (string, bool) {
	path, opts, ok := d.transcriptOptions(sess, window)
	if !ok {
		return "", false
	}
	opts.After, opts.Limit = mark.cursor, askTranscriptEntries
	page, err := transcriptview.Read(path, opts)
	if err != nil {
		return "", false
	}
	return replyAfter(page, mark, submittedAt, question)
}

func replyAfter(page transcriptview.Page, mark askMark, submittedAt time.Time, question string) (string, bool) {
	entries := page.Entries
	isPrompt := func(e transcriptview.Entry) bool {
		return e.Role == transcriptview.RoleUser && e.Kind == transcriptview.KindText
	}
	if !mark.joined {
		i := lastIndexFunc(entries, isPrompt)
		if i < 0 || !askPromptMatchesTurn(entries[i], submittedAt, question) {
			return "", false
		}
		entries = entries[i+1:]
		return assistantText(entries)
	}
	if page.Reset || mark.cursor == "" {
		i := lastIndexFunc(entries, isPrompt)
		if i <= lastIndexFunc(entries, func(e transcriptview.Entry) bool { return mark.last != "" && e.ID == mark.last }) && i >= 0 {
			return "", false
		}
		entries = entries[i+1:]
	} else if i := slices.IndexFunc(entries, isPrompt); i >= 0 {
		entries = entries[i+1:]
	}
	return assistantText(entries)
}

func askPromptMatchesTurn(prompt transcriptview.Entry, submittedAt time.Time, question string) bool {
	if prompt.At > 0 && !submittedAt.IsZero() {
		floor := submittedAt.Truncate(time.Second).Add(-askLateJoinTimeSlack).UnixMilli()
		if prompt.At < floor {
			return false
		}
	}
	want := strings.TrimSpace(transcriptText(promptBody(question)))
	got := strings.TrimSpace(prompt.Text)
	if want == "" || got == "" {
		return false
	}
	if prompt.Truncated {
		return strings.HasPrefix(want, got)
	}
	return got == want
}

func assistantText(entries []transcriptview.Entry) (string, bool) {
	var parts []string
	for _, e := range entries {
		if e.Role == transcriptview.RoleAssistant && e.Kind == transcriptview.KindText && strings.TrimSpace(e.Text) != "" {
			parts = append(parts, e.Text)
		}
	}
	if len(parts) == 0 {
		return "", false
	}
	return strings.Join(parts, "\n\n"), true
}

func lastIndexFunc[T any](s []T, f func(T) bool) int {
	for i := len(s) - 1; i >= 0; i-- {
		if f(s[i]) {
			return i
		}
	}
	return -1
}
