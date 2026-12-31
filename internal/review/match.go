package review

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"sort"
)

// HunkStage says where the lines of a hunk sit against the index: InWork for
// lines not staged yet, InIndex for lines staged. A hunk staged in part has
// both.
type HunkStage uint8

// Hunk stage marks.
const (
	InWork HunkStage = 1 << iota
	InIndex
)

// ErrNothingToStage is the error of a stage or an unstage of a hunk that has
// no line on that side of the index.
var ErrNothingToStage = errors.New("nothing to change")

// ErrHunkChanged is the error of a stage or an unstage of a hunk whose lines
// are not in the working file any more as they were shown.
var ErrHunkChanged = errors.New("the lines of this hunk changed after the diff was read. Read the diff again")

var errHunkNotRead = errors.New("this hunk is too large to change alone. Change the whole file")

const (
	markContext  = 3
	stageContext = 20
)

// DiffCall runs review-diff with params and returns its files. A client
// passes its own verb call, so the TUI and guios match hunks the same way.
type DiffCall func(params map[string]any) ([]File, error)

// Index is the two index diffs of one pane's worktree, by path: Unstaged
// (index to working state) and Staged (HEAD to index).
type Index struct {
	Unstaged, Staged map[string]*File
}

// IndexFiles reads one index diff of the pane's worktree through call. mode
// is IndexUnstaged or IndexStaged. path, when set, limits the diff to one
// file. lines is the context around each change.
func IndexFiles(call DiffCall, sess, win, mode, path string, lines int) (map[string]*File, error) {
	params := map[string]any{"session": sess, "window": win, "index": mode, "context": lines}
	if path != "" {
		params["paths"] = []string{path}
	}
	files, err := call(params)
	if err != nil {
		return nil, err
	}
	out := make(map[string]*File, len(files))
	for i := range files {
		out[files[i].Path] = &files[i]
	}
	return out, nil
}

// ReadIndex reads both index diffs of the pane's worktree.
func ReadIndex(call DiffCall, sess, win string) (*Index, error) {
	u, err := IndexFiles(call, sess, win, IndexUnstaged, "", markContext)
	if err != nil {
		return nil, err
	}
	s, err := IndexFiles(call, sess, win, IndexStaged, "", markContext)
	if err != nil {
		return nil, err
	}
	return &Index{Unstaged: u, Staged: s}, nil
}

// Marks returns the stage mark of each hunk of f, a file of the pane's whole
// diff. A nil Index gives no marks.
func (x *Index) Marks(f *File) []HunkStage {
	if x == nil || f == nil {
		return nil
	}
	u, s := x.Unstaged[f.Path], x.Staged[f.Path]
	areas := areasOf(f)
	marks := make([]HunkStage, len(f.Hunks))
	mark := func(runs []placedRun, side HunkStage) {
		for i := range runs {
			own := runs[i].owners(areas)
			for k, n := range own {
				if len(runs[i].share(areas, own, k)) > 0 {
					marks[n] |= side
				}
			}
		}
	}
	mark(placeFile(u, nil), InWork)
	mark(placeFile(s, u), InIndex)
	return marks
}

type workSpan struct{ lo, hi int }

func (s workSpan) meets(o workSpan) bool { return s.lo <= o.hi && o.lo <= s.hi }

type changeRun struct{ from, to, at, adds int }

func (h *Hunk) changeRuns() []changeRun {
	var runs []changeRun
	next := h.NewStart
	if h.NewLines == 0 {
		next++
	}
	for i := 0; i < len(h.Lines); {
		if op := h.Lines[i].Op; op != OpAdd && op != OpDelete {
			next++
			i++
			continue
		}
		r := changeRun{from: i, to: i, at: next}
		for ; r.to < len(h.Lines); r.to++ {
			op := h.Lines[r.to].Op
			if op == OpAdd {
				r.adds++
			} else if op != OpDelete {
				break
			}
		}
		runs = append(runs, r)
		next += r.adds
		i = r.to
	}
	return runs
}

func (h *Hunk) slides(r changeRun) []int {
	if r.adds != 0 && r.adds != r.to-r.from {
		return nil
	}
	same := func(a, b int) bool {
		return h.Lines[a].Text == h.Lines[b].Text && h.Lines[a].NoNewline == h.Lines[b].NoNewline
	}
	var out []int
	for n := 1; r.from-n >= 0 && h.Lines[r.from-n].Op == OpContext && same(r.from-n, r.to-n); n++ {
		out = append(out, -n)
	}
	for n := 0; r.to+n < len(h.Lines) && h.Lines[r.to+n].Op == OpContext && same(r.to+n, r.from+n); n++ {
		out = append(out, n+1)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		return max(a, -a) < max(b, -b)
	})
	return out
}

type carrier struct {
	u    *File
	gone map[int]workSpan
	kept map[int]int
}

func newCarrier(u *File) *carrier {
	c := &carrier{u: u}
	if u == nil {
		return c
	}
	c.gone, c.kept = map[int]workSpan{}, map[int]int{}
	for i := range u.Hunks {
		h := &u.Hunks[i]
		for _, r := range h.changeRuns() {
			for _, ln := range h.Lines[r.from:r.to] {
				if ln.Op == OpDelete {
					c.gone[ln.Old] = workSpan{r.at, r.at + r.adds}
				}
			}
		}
		for _, ln := range h.Lines {
			if ln.Op == OpContext {
				c.kept[ln.Old] = ln.New
			}
		}
	}
	return c
}

func (c *carrier) line(n int) (at int, where workSpan) {
	if at, ok := c.kept[n]; ok {
		return at, workSpan{at, at + 1}
	}
	if s, ok := c.gone[n]; ok {
		return 0, s
	}
	off := 0
	if c.u != nil {
		for i := range c.u.Hunks {
			h := &c.u.Hunks[i]
			if n < h.OldStart || h.OldLines == 0 && n == h.OldStart {
				break
			}
			off += h.NewLines - h.OldLines
		}
	}
	return n + off, workSpan{n + off, n + off + 1}
}

func (c *carrier) gaps(s workSpan) workSpan {
	lo := 1
	if s.lo > 1 {
		at, where := c.line(s.lo - 1)
		lo = where.lo
		if at != 0 {
			lo = at + 1
		}
	}
	hi, where := c.line(s.hi)
	if hi == 0 {
		hi = where.hi
	}
	return workSpan{lo, max(lo, hi)}
}

type placedRun struct {
	hunk  *Hunk
	run   changeRun
	span  workSpan
	adds  []int
	other []workSpan
}

func placeFile(x, u *File) []placedRun {
	if x == nil {
		return nil
	}
	c := newCarrier(u)
	var out []placedRun
	for i := range x.Hunks {
		h := &x.Hunks[i]
		for _, r := range h.changeRuns() {
			gaps := func(by int) workSpan { return c.gaps(workSpan{r.at + by, r.at + by + r.adds}) }
			p := placedRun{hunk: h, run: r, span: gaps(0)}
			for n := range r.adds {
				w, _ := c.line(r.at + n)
				p.adds = append(p.adds, w)
			}
			for _, by := range h.slides(r) {
				p.other = append(p.other, gaps(by))
			}
			out = append(out, p)
		}
	}
	return out
}

type hunkArea struct {
	all  workSpan
	runs []workSpan
}

func areasOf(f *File) []hunkArea {
	areas := make([]hunkArea, len(f.Hunks))
	for i := range f.Hunks {
		h := &f.Hunks[i]
		start := h.NewStart
		if h.NewLines == 0 {
			start++
		}
		areas[i].all = workSpan{start, start + h.NewLines}
		for _, r := range h.changeRuns() {
			areas[i].runs = append(areas[i].runs, workSpan{r.at, r.at + r.adds})
		}
	}
	return areas
}

func (a *hunkArea) changes(s workSpan) bool { return slices.ContainsFunc(a.runs, s.meets) }

func (a *hunkArea) covers(s workSpan) bool { return s.lo < a.all.hi && a.all.lo < s.hi }

func (p *placedRun) owners(areas []hunkArea) []int {
	for _, in := range []func(a *hunkArea, s workSpan) bool{(*hunkArea).changes, (*hunkArea).covers} {
		var own []int
		for i := range areas {
			if in(&areas[i], p.span) {
				own = append(own, i)
			}
		}
		if len(own) > 0 {
			return own
		}
	}
	for _, s := range p.other {
		for i := range areas {
			if areas[i].changes(s) {
				return []int{i}
			}
		}
	}
	return nil
}

func (p *placedRun) share(areas []hunkArea, own []int, k int) []int {
	var out []int
	add := 0
	for i := p.run.from; i < p.run.to; i++ {
		to := 0
		if p.hunk.Lines[i].Op == OpAdd {
			w := p.adds[add]
			add++
			for to+1 < len(own) && w >= areas[own[to+1]].all.lo {
				to++
			}
		}
		if to == k {
			out = append(out, i)
		}
	}
	return out
}

type pickedHunk struct {
	hunk  *Hunk
	lines []int
}

func pick(areas []hunkArea, runs []placedRun, n int) []pickedHunk {
	var out []pickedHunk
	for i := range runs {
		p := &runs[i]
		own := p.owners(areas)
		k := slices.Index(own, n)
		if k < 0 {
			continue
		}
		lines := p.share(areas, own, k)
		if len(lines) == 0 {
			continue
		}
		if last := len(out) - 1; last >= 0 && out[last].hunk == p.hunk {
			out[last].lines = append(out[last].lines, lines...)
		} else {
			out = append(out, pickedHunk{p.hunk, lines})
		}
	}
	return out
}

func (h *Hunk) unread() bool {
	if h.Rows > 0 && len(h.Lines) < h.Rows {
		return true
	}
	for _, l := range h.Lines {
		if l.Op == "" {
			return true
		}
	}
	return false
}

func stageDiffs(call DiffCall, sess, win, path string, unstage bool, lines int) (x, through *File, err error) {
	u, err := IndexFiles(call, sess, win, IndexUnstaged, path, lines)
	if err != nil || !unstage {
		return u[path], nil, err
	}
	s, err := IndexFiles(call, sess, win, IndexStaged, path, lines)
	return s[path], u[path], err
}

// StageParams fills the hunk, lines and context of a review-stage call for
// the numbered hunk of f, a file of the pane's whole diff. It reads the index
// diff the action works on again, so the hunk header matches the index as it
// is now. It returns ErrNothingToStage when no line of the hunk is on that side.
// The hunk can be in more than one hunk of that diff. The params are for the
// first of them: see StageHunk.
func StageParams(call DiffCall, sess, win string, f *File, hunk int, unstage bool, params map[string]any) error {
	lines := stageContext
	x, through, err := stageDiffs(call, sess, win, f.Path, unstage, lines)
	if err == nil && (x != nil && x.Truncated || through != nil && through.Truncated) {
		lines = markContext
		x, through, err = stageDiffs(call, sess, win, f.Path, unstage, lines)
	}
	if err != nil {
		return err
	}
	for _, f := range []*File{f, x, through} {
		if f == nil {
			continue
		}
		if f.Truncated {
			return errHunkNotRead
		}
		for i := range f.Hunks {
			if f.Hunks[i].unread() {
				return errHunkNotRead
			}
		}
	}
	picked := pick(areasOf(f), placeFile(x, through), hunk)
	if len(picked) == 0 {
		return ErrNothingToStage
	}
	p := picked[0]
	params["hunk"], params["context"] = p.hunk.Header, lines
	delete(params, "lines")
	if len(p.lines) < len(p.hunk.Changes()) {
		params["lines"] = p.lines
	}
	return nil
}

// StageUndo is the undo object of a review-stage result.
type StageUndo struct {
	Entries json.RawMessage `json:"entries"`
	After   json.RawMessage `json:"after"`
}

// StageCall runs review-stage with params and returns the undo of its result.
type StageCall func(params map[string]any) (StageUndo, error)

func findShown(call DiffCall, query map[string]any, f *File, hunk int) (*File, int, error) {
	q := maps.Clone(query)
	q["paths"] = []string{f.Path}
	if f.OldPath != "" {
		q["paths"] = []string{f.Path, f.OldPath}
	}
	files, err := call(q)
	if err != nil {
		return nil, 0, err
	}
	i := slices.IndexFunc(files, func(g File) bool { return g.Path == f.Path })
	if i < 0 {
		return nil, 0, ErrHunkChanged
	}
	now, h := &files[i], &f.Hunks[hunk]
	if now.Truncated || h.unread() {
		return nil, 0, errHunkNotRead
	}
	at := -1
	for i := range now.Hunks {
		n := &now.Hunks[i]
		if !slices.EqualFunc(n.Lines, h.Lines, func(a, b Line) bool {
			return a.Op == b.Op && a.Text == b.Text && a.NoNewline == b.NoNewline
		}) {
			continue
		}
		if n.OldStart == h.OldStart && n.NewStart == h.NewStart {
			return now, i, nil
		}
		if at >= 0 {
			return nil, 0, ErrHunkChanged
		}
		at = i
	}
	if at < 0 {
		return nil, 0, ErrHunkChanged
	}
	return now, at, nil
}

// StageHunk stages the numbered hunk of f, a file of the pane's whole diff, or
// unstages it: every line of an index diff that is at a change of the hunk in
// the working file, or between the first and the last line of the hunk. Removed
// lines go by the gap they leave, so the part of a run that is staged already
// does not matter. params are those of review-stage with session, window and
// action. A hunk that is staged in part can be more than one hunk of the index
// diff, and equal lines can move in that diff after a call, so this makes
// calls until no line of the hunk is left on that side. The undo takes all of
// them back, and when one fails the calls before it are undone.
//
// query is the review-diff call that showed f. The file is read again with it
// before each call and after the last one. When the lines of the hunk are not
// there any more the error is ErrHunkChanged, and nothing stays changed.
func StageHunk(diff DiffCall, stage StageCall, query map[string]any, f *File, hunk int, params map[string]any) (StageUndo, error) {
	sess, _ := params["session"].(string)
	win, _ := params["window"].(string)
	p := maps.Clone(params)
	p["path"] = f.Path
	var undo StageUndo
	for n := 0; n <= len(f.Hunks[hunk].Lines); n++ {
		var u StageUndo
		now, at, err := findShown(diff, query, f, hunk)
		if err == nil {
			err = StageParams(diff, sess, win, now, at, params["action"] == "unstage", p)
		}
		if n > 0 && errors.Is(err, ErrNothingToStage) {
			break
		}
		if err == nil {
			u, err = stage(p)
		}
		if err != nil {
			if n > 0 {
				back := maps.Clone(params)
				back["action"], back["undo"] = "undo", undo
				if _, uerr := stage(back); uerr != nil {
					return undo, errors.Join(errors.New("a part of the hunk is changed in the index"), err, uerr)
				}
			}
			return StageUndo{}, err
		}
		if n == 0 || !bytes.Equal(u.Entries, undo.After) {
			undo.Entries = u.Entries
		}
		undo.After = u.After
	}
	return undo, nil
}
