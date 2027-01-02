package main

import (
	"cmp"
	"context"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/dirwatch"
	"github.com/Gaurav-Gosain/tuios/internal/gitstate"
	"github.com/Gaurav-Gosain/tuios/internal/review"
	"tuios.dev/cellstr"
	"tuios.dev/ui/hit"
)

func init() {
	rexPanels = append(rexPanels, rexPanelType{"changes", "Changes", "Review live edits and comment on a line.", "dir base agent session window host", openChanges})
	rexMoves = append(rexMoves, rexMove{"stage", "Stage this change", "s"}, rexMove{"restore", "Restore the selection", "u"})
}

type rexChange struct {
	file *review.File
	hunk *review.Hunk
	line review.Line
}

func (l rexChange) note() review.Note {
	n := review.Note{Path: l.file.Path, Line: l.line.New, Side: review.SideNew, Quote: review.CleanQuote(l.line.Text), By: review.ByShell}
	if l.line.Op == review.OpDelete {
		n.Side = review.SideOld
		n.Line = l.line.Old
	}
	return n
}

type rexChanges struct {
	diff  *review.Diff
	lines []rexChange
}

func (c *rexChanges) find(n review.Note) int {
	for i, l := range c.lines {
		if l.file.Path == n.Path && (l.line.New == n.Line || l.line.Old == n.Line) {
			r := l.note()
			if n.Line == r.Line && n.Side == r.Side && n.Quote == r.Quote {
				return i + 1
			}
		}
	}
	return 0
}

func (c *rexChanges) set(d *rexDocument, diff *review.Diff) {
	var n review.Note
	if d.Line > 0 && d.Line <= len(c.lines) {
		n = c.lines[d.Line-1].note()
	}
	c.diff = diff
	c.lines = nil
	d.heads = nil
	d.lines = nil
	for i := range diff.Files {
		f := &diff.Files[i]
		d.heads = append(d.heads, len(c.lines)+1)
		if len(f.Hunks) == 0 {
			c.lines = append(c.lines, rexChange{file: f})
		}
		for j := range f.Hunks {
			h := &f.Hunks[j]
			for _, l := range h.Lines {
				c.lines = append(c.lines, rexChange{f, h, l})
			}
		}
	}
	for _, l := range c.lines {
		d.lines = append(d.lines, l.line.Text)
	}
	d.Line = cmp.Or(c.find(n), max(1, min(d.Line, len(c.lines))))
}

func observeRepo(d *rexDocument, root string) {
	if !filepath.IsAbs(root) {
		return
	}
	go func() {
		set, err := dirwatch.NewContentSet(func(string) { d.request() })
		if err != nil {
			return
		}
		defer set.Close()
		_ = set.Add(root)
		if dirs, ok := gitstate.WatchDirs(root); ok {
			for _, dir := range dirs {
				_ = set.Add(dir)
			}
		}
		names, _ := review.Git(context.Background(), root, nil, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
		for name := range strings.SplitSeq(names, "\x00") {
			select {
			case <-d.stop:
				return
			default:
			}
			if name != "" {
				_ = set.AddFile(filepath.Join(root, name))
			}
		}
		d.request()
		<-d.stop
	}()
}

func (o rexFileOptions) readDiff(e *review.Engine) (*review.Diff, string) {
	if o.Window != "" {
		var r struct {
			review.Diff
			Worktree string
		}
		if o.call("review-diff", map[string]any{"base": o.Base, "context": 3, "origins": true}, &r) {
			return &r.Diff, r.Worktree
		}
		return nil, ""
	}
	ctx := context.Background()
	if o.Host != "" || !filepath.IsAbs(o.Dir) {
		return nil, ""
	}
	_, _, root, ok := gitstate.Locate(o.Dir)
	if !ok {
		return nil, ""
	}
	if o.Base == "index" {
		opt, err := review.IndexOptions(ctx, root, review.IndexUnstaged)
		if err != nil {
			return nil, root
		}
		opt.Context = 3
		diff, _ := review.Build(ctx, opt)
		return diff, root
	}
	base, err := review.ResolveBase(ctx, root, o.Base, "", o.Base == "")
	if err != nil {
		return nil, ""
	}
	diff, _ := review.Build(ctx, review.Options{Dir: root, Base: base, Context: 3, Engine: e})
	return diff, root
}

func openChanges(v *rexBlockView) rexPanel {
	d := v.doc
	o := d.rexFileOptions
	c := &rexChanges{}
	e := review.NewEngine()
	watching := ""
	v.runPanel(func() func() {
		diff, root := o.readDiff(e)
		if o.Host == "" && root != "" && root != watching {
			watching = root
			observeRepo(d, root)
		}
		return func() {
			d.problem = ""
			if diff == nil {
				d.problem = "Cannot read changes. Check the repository or pane."
				diff = &review.Diff{}
			}
			if o.Window == "" && root != "" {
				d.Dir = root
			}
			c.set(d, diff)
		}
	})
	return c
}

func (*rexChanges) agents() bool { return true }

func (*rexChanges) changed(v *rexBlockView) {
	if v.doc.Window != "" {
		v.doc.request()
	} else {
		v.draw()
	}
}

func (c *rexChanges) move(v *rexBlockView, m string, from rexCaller) {
	d := v.doc
	if m == "refresh" {
		d.request()
		v.refresh()
		return
	}
	if d.Line < 1 || d.Line > len(c.lines) {
		return
	}
	switch m {
	case "stage", "restore":
		l := c.lines[d.Line-1]
		if l.hunk == nil {
			return
		}
		label := "Stage"
		if m == "restore" {
			label = "Discard"
		}
		opts := d.rexFileOptions
		v.pick(from, label+" the selected change in "+l.file.Path+"?  "+l.hunk.Header, []string{"Cancel", label}, func(i int) {
			if i != 1 {
				return
			}
			v.sending = true
			go func() {
				success := l.apply(opts, m)
				v.feed <- func() {
					v.sending = false
					v.note = "Change refused. Check the file and its permissions."
					if success {
						v.note = map[string]string{"stage": "Staged the change.", "restore": "Restored the original lines."}[m]
					}
					d.request()
					v.draw()
				}
			}()
		})
	case "author":
		if d.Window == "" {
			v.documentMove(m, from)
		} else {
			v.note = "The pane owns this review."
		}
	case "notes":
		next, first := 0, 0
		for _, note := range d.Notes {
			n := c.find(note.Note)
			if n > 0 && (first == 0 || n < first) {
				first = n
			}
			if n > d.Line && (next == 0 || n < next) {
				next = n
			}
		}
		d.Line = cmp.Or(next, first, d.Line)
	default:
		v.documentMove(m, from)
	}
}

func (l rexChange) apply(o rexFileOptions, method string) bool {
	if l.hunk == nil {
		return false
	}
	h := l.hunk
	if o.Window != "" {
		current, _ := o.readDiff(nil)
		f := current.FileByPath(l.file.Path)
		if f == nil {
			return false
		}
		now := f.HunkByHeader(h.Header)
		if now == nil || now.Sum() != h.Sum() {
			return false
		}
		args := map[string]any{"path": f.Path, "hunk": h.Header, "context": 3}
		if method == "stage" {
			args["action"] = "stage"
			return o.call("review-stage", args, nil)
		}
		args["action"] = "revert"
		args["sum"] = h.Sum()
		args["base"] = o.Base
		return o.call("review-revert", args, nil)
	}
	ctx := context.Background()
	f, err := review.IndexChange(ctx, o.Dir, review.IndexUnstaged, l.file.Path, 3, 0)
	if err != nil || f == nil || f.Binary || f.Status == review.StatusRenamed {
		return false
	}
	now := f.HunkByHeader(h.Header)
	if now == nil || now.Sum() != h.Sum() {
		return false
	}
	if method == "stage" {
		if f.Status == review.StatusUntracked || f.Status == review.StatusDeleted {
			return false
		}
		patch, err := review.SelectionPatch(f, now, now.Changes(), false)
		return err == nil && review.ApplyToIndex(ctx, o.Dir, patch, false) == nil
	}
	if f.Status == review.StatusUntracked {
		return false
	}
	patch, err := review.RevertPatch(f, now)
	return err == nil && review.ApplyToWork(ctx, o.Dir, patch, false) == nil
}

func (c *rexChanges) draw(v *rexBlockView, w, h int) {
	d := v.doc
	split := 0
	if w >= 100 {
		split = min(38, w/4)
	}
	x := 2
	if split > 0 {
		x = split + 3
	}
	count := ""
	if c.diff != nil {
		t := c.diff.Totals
		count = rexDelta(t.Added, t.Removed)
	}
	v.chrome("Changes", count, split)
	if d.Line <= 0 || d.Line > len(c.lines) {
		v.text(2, 4, w-4, cmp.Or(v.note, d.problem, "No changes to review."), v.dim)
		v.action(2, "r", "Refresh", "refresh")
		return
	}
	l := c.lines[d.Line-1]
	width := w - x - 2
	if split > 0 {
		v.text(2, 4, split-4, "Files", v.bold)
		active := 0
		for i, n := range d.heads {
			if n <= d.Line {
				active = i
			}
		}
		start := max(0, active-(h-10)/6)
		for i := start; i < len(d.heads); i++ {
			y := 6 + (i-start)*3
			if y+1 >= h-4 {
				break
			}
			f := &c.diff.Files[i]
			top, bottom := v.bold, v.dim
			if i == active {
				top, bottom = v.key, v.muted
				v.fill(1, y, split-2, 2, v.panel)
			}
			v.text(2, y, split-4, plainLine(f.Path), top)
			v.fileDelta(split-2, y+1, f.Added, f.Removed, c.diff.Totals.Removed, bottom)
			v.region(1, y, split-2, 2, hit.Row, d.heads[i])
		}
	}
	v.text(x, 4, width, plainLine(l.file.Path), v.bold)
	if l.hunk != nil {
		space := width
		if split == 0 {
			space -= 9
		}
		v.text(x, 5, space, plainLine(l.hunk.Header), v.dim)
	}
	byLine := map[int][]string{}
	for _, n := range d.Notes {
		tag := "Sent"
		if n.Queued {
			tag = "Queued"
		}
		if n.Read {
			tag = "Read"
		}
		if j := c.find(n.Note); j > 0 {
			byLine[j] = append(byLine[j], cellstr.Wrap(tag+" · "+n.Note.Text, width-8, cellstr.WrapOptions{})...)
		}
	}
	type row struct {
		num        int
		sign, text string
		st         uint16
	}
	var rows []row
	focus, end := 0, 0
	for i, r := range c.lines {
		if r.file != l.file {
			continue
		}
		n := i + 1
		if i > 0 && r.hunk != nil && c.lines[i-1].file == r.file && r.hunk != c.lines[i-1].hunk {
			rows = append(rows, row{n, "", plainLine(r.hunk.Header), v.dim})
		}
		if n == d.Line {
			focus = len(rows)
		}
		num, sign, st := r.line.New, " ", uint16(0)
		switch r.line.Op {
		case review.OpAdd:
			sign, st = "+", v.good
		case review.OpDelete:
			sign, st, num = "−", v.bad, r.line.Old
		}
		s := strings.ReplaceAll(plainLine(r.line.Text), "\t", "    ")
		if r.hunk == nil {
			s = cmp.Or(r.file.WhySkipped(), "No text difference.")
		}
		for j, part := range cellstr.Wrap(s, width-7, cellstr.WrapOptions{}) {
			label := ""
			if j == 0 && num > 0 {
				label = strconv.Itoa(num) + " " + sign
			}
			rows = append(rows, row{n, label, part, st})
		}
		for _, s := range byLine[n] {
			rows = append(rows, row{n, "·", s, v.key})
		}
		if n == d.Line {
			end = len(rows)
		}
	}
	room := h - 12
	v.page = max(1, room-2)
	start := min(max(0, len(rows)-room), max(0, min(focus, max(focus-room/2, end-room))))
	for i := start; i < min(len(rows), start+room); i++ {
		r, y := rows[i], 7+i-start
		label := v.dim
		if r.st == v.good || r.st == v.bad || r.st == v.key {
			v.fill(x, y, width, 1, v.panel)
			label = r.st
		}
		if r.num == d.Line {
			v.text(x, y, 1, "▎", v.accent)
			label = v.key
		}
		v.text(x+1, y, 5, r.sign, label)
		v.text(x+7, y, width-7, r.text, r.st)
		v.region(x, y, width, 1, hit.Row, r.num)
	}
	name := cmp.Or(d.Window, "Choose author")
	if q := v.author(); q != nil {
		name = q.label()
	}
	if c.diff.Truncated {
		name = "Partial diff. Review the remaining files in Git."
	}
	v.text(x, h-4, width, cmp.Or(v.note, name), v.dim)
	z := v.action(2, "c", "Note", "comment")
	z = v.action(z, "s", "Stage", "stage")
	z = v.action(z, "u", "Discard", "restore")
	if w >= 62 && d.Window == "" {
		z = v.action(z, "a", "Author", "author")
		z = v.action(z, "n", "Next note", "notes")
	}
	if w >= 78 {
		v.action(z, "r", "Refresh", "refresh")
	}
	if split == 0 {
		v.hint(w-9, 5, 3, "←", "")
		v.hint(w-6, 5, 2, "→", "")
	}
}
