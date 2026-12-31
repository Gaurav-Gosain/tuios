package session

import (
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/review"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

const reviewEditPages = 20

var reviewReadOnlyTools = []string{"Read", "Grep", "Glob", "LS", "WebFetch", "WebSearch", "TodoWrite", "NotebookRead", "BashOutput"}

type reviewEdit struct {
	at     int64
	path   string
	lines  map[string]bool
	all    bool
	writes bool
}

type reviewEditCache struct {
	mu    sync.Mutex
	files map[string]reviewEditFile
}

type reviewEditFile struct {
	size    int64
	from    int64
	edits   []reviewEdit
	settled int
	next    string
}

func (d *Daemon) editsOf(sess *Session, pane string, from int64) ([]reviewEdit, bool) {
	path, harnessID, format, tsess, leaf, joined := sess.transcriptViewOf(pane)
	if !joined {
		return nil, false
	}
	reg := d.agentMatcher.registry
	if reg == nil {
		return nil, false
	}
	if tr := reg.TranscriptFor(harnessID); tr == nil || tr.Reader != format || !transcriptview.Known(format) {
		return nil, false
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, false
	}
	c := &d.reviewEditCache
	c.mu.Lock()
	f, ok := c.files[path]
	c.mu.Unlock()
	if ok && f.size == info.Size() && f.from <= from {
		return f.edits, true
	}
	opts := transcriptview.Options{Limit: transcriptview.MaxLimit, Format: format, Session: tsess, Leaf: leaf}
	if !ok || f.from > from || !f.grow(path, opts) {
		if f, err = readReviewEdits(path, opts, from); err != nil {
			return nil, false
		}
	}
	f.size = info.Size()
	c.mu.Lock()
	if c.files == nil {
		c.files = map[string]reviewEditFile{}
	}
	c.files[path] = f
	c.mu.Unlock()
	return f.edits, true
}

func readReviewEdits(path string, opts transcriptview.Options, from int64) (reviewEditFile, error) {
	var f reviewEditFile
	var older []reviewEdit
	oldest := int64(1<<63 - 1)
	for i := range reviewEditPages {
		page, err := transcriptview.Read(path, opts)
		if err != nil {
			return f, err
		}
		for _, e := range page.Entries {
			if e.At > 0 && e.At < oldest {
				oldest = e.At
			}
		}
		if i == 0 {
			n, next := page.Settled()
			f.edits = entryEdits(nil, page.Entries[:n])
			f.settled = len(f.edits)
			f.edits = entryEdits(f.edits, page.Entries[n:])
			if opts.Format == transcriptview.FormatClaude || opts.Format == transcriptview.FormatCodex {
				f.next = next
			}
		} else {
			older = entryEdits(older, page.Entries)
		}
		if oldest < from {
			f.from = oldest
			break
		}
		if page.Older == "" {
			break
		}
		opts.Before = page.Older
	}
	f.settled += len(older)
	f.edits = append(older, f.edits...)
	return f, nil
}

func (f *reviewEditFile) grow(path string, opts transcriptview.Options) bool {
	if f.next == "" {
		return false
	}
	edits, next := slices.Clone(f.edits[:f.settled]), f.next
	for range reviewEditPages {
		opts.After = next
		page, err := transcriptview.Read(path, opts)
		if err != nil || page.Reset {
			return false
		}
		n, at := page.Settled()
		if page.More && n == 0 {
			n, at = len(page.Entries), page.Cursor
		}
		edits, next = entryEdits(edits, page.Entries[:n]), at
		if !page.More {
			f.settled, f.next = len(edits), next
			f.edits = entryEdits(edits, page.Entries[n:])
			return true
		}
	}
	return false
}

func entryEdits(edits []reviewEdit, entries []transcriptview.Entry) []reviewEdit {
	for _, e := range entries {
		if e.Kind != transcriptview.KindToolCall {
			continue
		}
		switch {
		case e.Diff != nil:
			ed := reviewEdit{at: e.At, path: e.Diff.File, lines: map[string]bool{}, all: e.Diff.Truncated}
			for _, h := range e.Diff.Hunks {
				for _, l := range h.Lines {
					if l.Op == "+" {
						ed.lines[l.Text] = true
					}
				}
			}
			edits = append(edits, ed)
		case !slices.Contains(reviewReadOnlyTools, e.Tool):
			edits = append(edits, reviewEdit{at: e.At, writes: true})
		}
	}
	return edits
}

func (d *Daemon) reviewJudge(sess *Session, pane, root string, from, to int64) func(path, text string) review.Verdict {
	return d.reviewEditJudge(sess, pane, root, from, to, 0)
}

func (d *Daemon) reviewClaim(sess *Session, pane, root string, from, to, snapped int64) func(path, text string) review.Verdict {
	return d.reviewEditJudge(sess, pane, root, from, to, snapped)
}

func (d *Daemon) reviewEditJudge(sess *Session, pane, root string, from, to, snapped int64) func(path, text string) review.Verdict {
	claim := snapped != 0
	if sess == nil {
		return nil
	}
	fromMs, toMs := from/1e6, to/1e6
	edits, ok := d.editsOf(sess, pane, fromMs)
	if !ok {
		return nil
	}
	var in []reviewEdit
	writes := false
	for _, e := range edits {
		if e.at != 0 && (e.at < fromMs || e.at > toMs) {
			continue
		}
		if e.writes {
			if !claim || e.at == 0 || e.at <= snapped/1e6 {
				writes = true
			}
			continue
		}
		in = append(in, e)
	}
	return func(path, text string) review.Verdict {
		for _, e := range in {
			p := e.path
			if filepath.IsAbs(p) {
				if rel, err := filepath.Rel(root, p); err == nil {
					p = filepath.ToSlash(rel)
				}
			}
			if p == path && (e.all || e.lines[text]) {
				return review.Made
			}
		}
		switch {
		case writes && claim:
			return review.PersonUnsure
		case writes:
			return review.Unsure
		}
		return review.NotMade
	}
}
